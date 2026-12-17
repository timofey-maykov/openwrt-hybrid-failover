package amnezia

import (
	"context"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amnezia-vpn/libagw/gateway"
)

// Production gateway RSA public key from the signed AmneziaVPN 5.1.0 client.
// libagw encrypts the envelope before transport. Never take a gateway or key
// from an imported profile or forward requests to a redirect target.
//
//go:embed gateway.pub
var gatewayPEM []byte

const identityFile = "/etc/hybrid-failover/amnezia.seed"

type APIError string

func (e APIError) Error() string { return string(e) }

type Country struct {
	Code      string   `json:"server_country_code"`
	Name      string   `json:"server_country_name"`
	Protocols []string `json:"available_protocols"`
}

type Account struct {
	Slots      []int     `json:"router_slots"`
	Expire     int64     `json:"expire,omitempty"`
	Countries  []Country `json:"available_countries"`
	Active     int       `json:"active_device_count"`
	Max        int       `json:"max_device_count"`
	Registered bool      `json:"registered"`
	Protocol   string    `json:"protocol"`
}

type apiResponse struct {
	EndDate string `json:"subscription_end_date"`
	Message string `json:"message"`
	Account
	Status int    `json:"http_status"`
	Config string `json:"config"`
	Issued []struct {
		ID string `json:"installation_uuid"`
	} `json:"issued_configs"`
}

type API struct {
	slot                     int
	token, region, preferred string
	seed                     []byte
	post                     func(context.Context, string, []byte, gateway.PostOptions) (gateway.Response, error)
}

func countryCode(s string) bool {
	return len(s) == 2 && s[0] >= 'a' && s[0] <= 'z' && s[1] >= 'a' && s[1] <= 'z'
}

func protocolOK(s string) bool { return s == "awg" || s == "vless" }

// ParseAccessKey is offline. Embedded profiles always take precedence.
func ParseAccessKey(raw string) (*API, error) {
	d, err := decodeDocument(raw, "")
	if err != nil {
		return nil, err
	}
	if _, err = extractProxyURI(d); !errors.Is(err, ErrAPIKey) {
		return nil, ErrUnsupportedExport
	}
	a, _ := d["api_config"].(map[string]any)
	auth, _ := d["auth_data"].(map[string]any)
	token, _ := auth["api_key"].(string)
	region := strings.ToLower(stringField(a, "user_country_code"))
	if a["service_type"] != "amnezia-premium" || len(token) == 0 || len(token) > 4096 || !countryCode(region) {
		return nil, APIError("amnezia_api")
	}
	preferred := stringField(a, "service_protocol")
	if !protocolOK(preferred) {
		preferred = "awg"
	}
	return &API{token: token, region: region, preferred: preferred}, nil
}

// Install a complete random seed atomically, including on concurrent first use.
// Losing this file changes the installation ID and costs a new device slot.
func loadSeed(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		dir := filepath.Dir(path)
		if err = os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		tmp, e := os.CreateTemp(dir, ".amnezia-")
		if e != nil {
			return nil, e
		}
		defer os.Remove(tmp.Name())
		b = make([]byte, 32)
		if _, err = rand.Read(b); err == nil {
			_, err = tmp.Write(b)
		}
		if e = tmp.Close(); err == nil {
			err = e
		}
		if err != nil {
			return nil, err
		}
		if err = os.Link(tmp.Name(), path); os.IsExist(err) {
			b, err = os.ReadFile(path)
		}
	}
	if err != nil || len(b) != 32 {
		return nil, APIError("storage")
	}
	return b, nil
}

func (a *API) derive(label string) []byte {
	if a.slot > 1 {
		label += ":" + strconv.Itoa(a.slot)
	}
	mac := hmac.New(sha256.New, a.seed)
	mac.Write([]byte(label + "\x00" + a.token))
	return mac.Sum(nil)
}

func (a *API) uuid(label string) string {
	b := a.derive(label)
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (a *API) request(ctx context.Context, method string, p map[string]any) (apiResponse, error) {
	var out apiResponse
	if a.seed == nil {
		seed, err := loadSeed(identityFile)
		if err != nil {
			return out, APIError("storage")
		}
		a.seed = seed
	}
	if a.post == nil {
		c := gateway.New(gateway.Config{
			GatewayEndpoint: "http://gw.amnezia.org:80/",
			PublicKeyPEM:    gatewayPEM,
			HTTPClient:      &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		})
		a.post = c.Post
	}
	const service = "amnezia-premium"
	p["cli_name"] = "Hybrid Failover"
	p["os_version"] = "openwrt"
	p["app_version"] = "5.1.0" // Gateway compatibility version.
	p["app_language"] = "en"
	p["installation_uuid"] = a.uuid("installation")
	p["service_type"] = service
	p["user_country_code"] = a.region
	p["auth_data"] = map[string]string{"api_key": a.token}
	data, _ := json.Marshal(p)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := a.post(ctx, "v1/"+method, data, gateway.PostOptions{ServiceType: service, UserCountryCode: a.region})
	if err != nil {
		return out, APIError("amnezia_network")
	}
	if json.Unmarshal(res.Body, &out) != nil {
		return apiResponse{}, APIError("amnezia_response")
	}
	switch out.Status {
	case 200, 201, 204:
		return out, nil
	case 401, 403, 404:
		return out, APIError("amnezia_denied")
	case 402, 428:
		return out, APIError("amnezia_confirm")
	case 409:
		return out, APIError("amnezia_limit")
	case 422:
		if strings.TrimSpace(out.Message) == "Failed to retrieve subscription information. Is it activated?" {
			return out, APIError("amnezia_expired")
		}
		return out, APIError("amnezia_response")
	case 501:
		return out, APIError("amnezia_version")
	case 408:
		return out, APIError("amnezia_network")
	case 429:
		return out, APIError("amnezia_rate")
	default:
		return out, APIError("amnezia_response")
	}
}

func (a *API) Info(ctx context.Context) (Account, error) {
	r, err := a.request(ctx, "account_info", map[string]any{})
	if err != nil {
		return Account{}, err
	}
	account := Account{Active: r.Active, Max: r.Max, Protocol: a.preferred}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", time.DateTime, time.DateOnly} {
		if end, err := time.Parse(layout, r.EndDate); err == nil {
			account.Expire = end.Unix()
			break
		}
	}
	for slot := 1; slot <= MaxSlots; slot++ {
		device := *a
		device.slot = slot
		for _, issued := range r.Issued {
			if strings.EqualFold(strings.Trim(issued.ID, "{}"), device.uuid("installation")) {
				account.Slots = append(account.Slots, slot)
				if slot == max(1, a.slot) {
					account.Registered = true
				}
				break
			}
		}
	}
	for _, c := range r.Countries {
		c.Code = strings.ToLower(c.Code)
		c.Protocols = slices.DeleteFunc(c.Protocols, func(p string) bool { return !protocolOK(p) })
		if countryCode(c.Code) && len(c.Protocols) > 0 {
			account.Countries = append(account.Countries, c)
		}
	}
	if len(account.Countries) == 0 {
		return Account{}, APIError("amnezia_country")
	}
	return account, nil
}

func (a *API) privateKey() []byte {
	b := a.derive("awg")
	b[0] &= 248
	b[31] = b[31]&127 | 64
	return b
}

func (a *API) profile(ctx context.Context, info Account, country, proto string) (string, error) {
	if info.Max > 0 && info.Active >= info.Max && !info.Registered {
		return "", APIError("amnezia_limit")
	}
	if !slices.ContainsFunc(info.Countries, func(c Country) bool { return c.Code == country && slices.Contains(c.Protocols, proto) }) {
		return "", APIError("amnezia_country")
	}
	pub := a.uuid("vless")
	priv := ""
	if proto == "awg" {
		b := a.privateKey()
		key, err := ecdh.X25519().NewPrivateKey(b)
		if err != nil {
			return "", APIError("amnezia_response")
		}
		priv = base64.StdEncoding.EncodeToString(b)
		pub = base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
	}
	r, err := a.request(ctx, "config", map[string]any{"server_country_code": country, "service_protocol": proto, "public_key": pub, "is_connect_event": true})
	if err != nil {
		return "", err
	}
	return apiProfile(r.Config, proto, pub, priv)
}

func apiProfile(raw, proto, pub, priv string) (string, error) {
	fail := APIError("amnezia_response")
	doc, err := decodeDocument("vpn://"+strings.TrimPrefix(raw, "vpn://"), priv)
	if err != nil {
		return "", fail
	}
	link, err := extractProxyURI(doc)
	if err != nil {
		return "", fail
	}
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" || u.Port() == "" {
		return "", fail
	}
	if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
		return "", fail
	}
	if proto == "awg" {
		p, err := ParseAWG2URI(link)
		if err != nil || p.PrivateKey != priv || u.Query().Get("address") == "" {
			return "", fail
		}
		if _, err := netip.ParsePrefix(p.Address); err != nil {
			return "", fail
		}
		for _, values := range u.Query() {
			for _, v := range values {
				if strings.ContainsAny(v, "\r\n\x00") {
					return "", fail
				}
			}
		}
		for _, k := range []string{p.PublicKey, p.PresharedKey, p.HeaderProtectionKey} {
			if k == "" {
				continue
			}
			if b, e := base64.StdEncoding.DecodeString(k); e != nil || len(b) != 32 {
				return "", fail
			}
		}
	} else if proto != "vless" || u.Scheme != "vless" || u.User.Username() != pub || u.Query().Get("security") != "reality" || u.Query().Get("pbk") == "" {
		return "", fail
	}
	return link, nil
}

// SubscriptionURL stores the chosen country and protocol outside the opaque
// access key. A bare access key must never register a device implicitly.
func SubscriptionURL(key, country, protocol string) (string, error) {
	if !countryCode(country) || !protocolOK(protocol) || strings.Contains(key, "#") {
		return "", APIError("amnezia_country")
	}
	if _, err := ParseAccessKey(key); err != nil {
		return "", APIError("amnezia_api")
	}
	return key + "#hf=" + country + "," + protocol, nil
}

func FetchSubscription(ctx context.Context, raw string) (uri, title string, expire int64, err error) {
	raw, slot := splitSlot(raw)
	key, selection, ok := strings.Cut(raw, "#hf=")
	country, protocol, pair := strings.Cut(selection, ",")
	if !ok || !pair || !countryCode(country) || !protocolOK(protocol) {
		return "", "", 0, APIError("amnezia_country")
	}
	a, e := ParseAccessKey(key)
	if a != nil {
		a.slot = slot
	}
	if e != nil {
		return "", "", 0, APIError("amnezia_api")
	}
	title = "Amnezia " + strings.ToUpper(country) + " " + strings.ToUpper(protocol)
	info, e := a.Info(ctx)
	if e != nil {
		return "", title, 0, e
	}
	link, e := a.profile(ctx, info, country, protocol)
	if e != nil {
		return "", title, info.Expire, e
	}
	return link + "#" + url.PathEscape(title), title, info.Expire, nil
}

// KeyID compares decoded credentials even if compression, padding or metadata differ.
func KeyID(raw string) ([32]byte, error) {
	raw, slot := splitSlot(raw)
	key, _, _ := strings.Cut(raw, "#")
	a, e := ParseAccessKey(key)
	if e != nil {
		return [32]byte{}, APIError("amnezia_api")
	}
	if slot > 1 {
		return sha256.Sum256([]byte(a.token + "\x00slot:" + strconv.Itoa(slot))), nil
	}
	return sha256.Sum256([]byte(a.token)), nil
}

func NextSubscription(ctx context.Context, raw string, siblings ...string) (string, error) {
	raw, slot := splitSlot(raw)
	key, choice, _ := strings.Cut(raw, "#hf=")
	current, proto, _ := strings.Cut(choice, ",")
	a, err := ParseAccessKey(key)
	if a != nil {
		a.slot = slot
	}
	if err != nil || !countryCode(current) || !protocolOK(proto) {
		return "", APIError("amnezia_api")
	}
	info, err := a.Info(ctx)
	if err != nil {
		return "", err
	}
	// Do not re-register a device removed by the account owner during failover.
	if !info.Registered {
		return "", APIError("amnezia_denied")
	}
	for _, other := range siblings {
		base, _ := splitSlot(other)
		k, sel, _ := strings.Cut(base, "#hf=")
		if k == key {
			cc, _, _ := strings.Cut(sel, ",")
			info.Countries = slices.DeleteFunc(info.Countries, func(c Country) bool { return c.Code == cc })
		}
	}
	next := nextCountry(info.Countries, current, proto)
	if next == "" {
		return "", APIError("amnezia_country")
	}
	u, e := SubscriptionURL(key, next, proto)
	if e != nil {
		return "", e
	}
	return slotURL(u, slot), nil
}

func nextCountry(countries []Country, current, proto string) string {
	var codes []string
	for _, c := range countries {
		if c.Code != current && slices.Contains(c.Protocols, proto) {
			codes = append(codes, c.Code)
		}
	}
	if len(codes) == 0 {
		return ""
	}
	slices.Sort(codes)
	i, _ := slices.BinarySearch(codes, current)
	return codes[i%len(codes)]
}

// OwnsProfile prevents a stale subscription index from rotating another key.
func OwnsProfile(raw, link string) bool {
	raw, slot := splitSlot(raw)
	key, choice, _ := strings.Cut(raw, "#hf=")
	_, proto, _ := strings.Cut(choice, ",")
	a, err := ParseAccessKey(key)
	if a != nil {
		a.slot = slot
	}
	if err != nil {
		return false
	}
	a.seed, err = os.ReadFile(identityFile)
	if err != nil || len(a.seed) != 32 {
		return false
	}
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	if proto == "vless" {
		return u.Scheme == "vless" && u.User.Username() == a.uuid("vless")
	}
	return proto == "awg" && u.Scheme == "awg2" && u.Query().Get("private_key") == base64.StdEncoding.EncodeToString(a.privateKey())
}
