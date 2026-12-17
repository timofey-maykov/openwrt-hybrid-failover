package amnezia

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amnezia-vpn/libagw/gateway"
)

func apiFixture(t *testing.T, doc string) string {
	t.Helper()
	buf := bytes.NewBuffer(binary.BigEndian.AppendUint32(nil, uint32(len(doc))))
	w := zlib.NewWriter(buf)
	if _, err := w.Write([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return "vpn://" + base64.URLEncoding.EncodeToString(buf.Bytes())
}

const testKeyJSON = `{"config_version":2,"api_config":{"service_type":"amnezia-premium","service_protocol":"awg","user_country_code":"ru","api_endpoint":"https://invalid.example"},"auth_data":{"api_key":"synthetic-access"}}`

func TestAPIProfiles(t *testing.T) {
	ctx := context.Background()
	key := apiFixture(t, testKeyJSON)
	if _, err := DecodeVPNURI(key); !errors.Is(err, ErrAPIKey) {
		t.Fatal("must remain offline")
	}
	a, err := ParseAccessKey(key)
	if err != nil {
		t.Fatal(err)
	}
	a.seed = bytes.Repeat([]byte{13}, 32)
	id := a.uuid("installation")
	configs := 0
	a.post = func(ctx context.Context, path string, body []byte, opts gateway.PostOptions) (gateway.Response, error) {
		var p map[string]any
		if json.Unmarshal(body, &p) != nil || p["installation_uuid"] != id || p["api_endpoint"] != nil || opts.ServiceType != "amnezia-premium" || opts.UserCountryCode != "ru" || p["auth_data"].(map[string]any)["api_key"] != "synthetic-access" {
			t.Fatal("bad request")
		}
		if path == "v1/account_info" {
			return gateway.Response{Body: []byte(fmt.Sprintf(`{"http_status":200,"subscription_end_date":"2030-01-01T00:00:00Z","active_device_count":2,"max_device_count":2,"issued_configs":[{"installation_uuid":"%s"},{"installation_uuid":"private-device"}],"available_countries":[{"server_country_code":"DE","available_protocols":["awg","unknown","vless"]},{"server_country_code":"zz","available_protocols":["other"]}]}`, id))}, nil
		}
		if path != "v1/config" || p["server_country_code"] != "de" {
			t.Fatal("bad endpoint or country")
		}
		configs++
		pub := p["public_key"].(string)
		var doc string
		switch p["service_protocol"] {
		case "awg":
			if strings.Contains(string(body), base64.StdEncoding.EncodeToString(a.derive("awg"))) {
				t.Fatal("private key sent to gateway")
			}
			doc = fmt.Sprintf(`{"containers":[{"container":"amnezia-awg","awg":{"last_config":"{\"hostName\":\"192.0.2.10\",\"port\":51820,\"client_ip\":\"10.7.0.2/32\",\"client_priv_key\":\"$WIREGUARD_CLIENT_PRIVATE_KEY\",\"server_pub_key\":\"%s\",\"Jc\":4}"}}]}`, pub)
		case "vless":
			doc = fmt.Sprintf(`{"containers":[{"container":"amnezia-xray","xray":{"last_config":{"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"192.0.2.11","port":443,"users":[{"id":"%s","flow":"xtls-rprx-vision"}]}]},"streamSettings":{"security":"reality","realitySettings":{"publicKey":"%s","fingerprint":"firefox"}}}]}}}]}`, pub, base64.RawURLEncoding.EncodeToString(a.seed))
		default:
			t.Fatal("unsupported protocol")
		}
		b, _ := json.Marshal(map[string]any{"http_status": 201, "config": apiFixture(t, doc)})
		return gateway.Response{Body: b}, nil
	}
	i, err := a.Info(ctx)
	if err != nil || configs != 0 || len(i.Countries) != 1 || len(i.Countries[0].Protocols) != 2 || !i.Registered || i.Expire != 1893456000 {
		t.Fatal("account selection")
	}
	summary, _ := json.Marshal(i)
	for _, secret := range []string{id, "private-device", "synthetic-access"} {
		if bytes.Contains(summary, []byte(secret)) {
			t.Fatal("account info leaked")
		}
	}
	if _, e := a.profile(ctx, i, "us", "awg"); e != APIError("amnezia_country") {
		t.Fatal(e)
	}
	i.Registered = false
	if _, e := a.profile(ctx, i, "de", "awg"); e != APIError("amnezia_limit") || configs != 0 {
		t.Fatal("issued despite limit")
	}
	i.Registered = true
	link, e := a.profile(ctx, i, "de", "awg")
	if e != nil {
		t.Fatal(e)
	}
	p, e := ParseAWG2URI(link)
	if e != nil || p.Address != "10.7.0.2/32" || p.Jc != "4" {
		t.Fatal("bad AWG")
	}
	k, _ := base64.StdEncoding.DecodeString(p.PrivateKey)
	sk, e := ecdh.X25519().NewPrivateKey(k)
	if e != nil || base64.StdEncoding.EncodeToString(sk.PublicKey().Bytes()) != p.PublicKey {
		t.Fatal("mismatched keypair")
	}
	again, e := a.profile(ctx, i, "de", "awg")
	if e != nil || again != link {
		t.Fatal("unstable refresh")
	}
	v, e := a.profile(ctx, i, "de", "vless")
	if e != nil {
		t.Fatal(e)
	}
	u, _ := url.Parse(v)
	if u.User.Username() != a.uuid("vless") || u.Query().Get("flow") != "xtls-rprx-vision" || u.Query().Get("fp") != "firefox" {
		t.Fatal("bad VLESS")
	}
}

func TestAPIRefusesInvalidSource(t *testing.T) {
	key := apiFixture(t, testKeyJSON)
	if s, err := SubscriptionURL(key, "de", "vless"); err != nil || s != key+"#hf=de,vless" {
		t.Fatal("subscription selection")
	}
	for _, raw := range []string{key, key + "#hf=de,no", key + "#hf=../,awg", key + "#hf=de,awg#other", "vpn://bogus#hf=de,awg"} {
		if _, _, _, err := FetchSubscription(context.Background(), raw); err == nil {
			t.Fatal("accepted invalid source")
		}
	}
	for _, doc := range []string{strings.ReplaceAll(testKeyJSON, "amnezia-premium", "unknown"), strings.ReplaceAll(testKeyJSON, "synthetic-access", ""), strings.ReplaceAll(testKeyJSON, "\"ru\"", "\"../\"")} {
		if _, err := ParseAccessKey(apiFixture(t, doc)); err == nil {
			t.Fatal("accepted invalid key")
		}
	}
	if _, err := apiProfile(key, "awg", "a", "b"); err == nil {
		t.Fatal("recursive API key accepted")
	}
}
func TestAPIStatus(t *testing.T) {
	a := &API{seed: make([]byte, 32)}
	for code, want := range map[int]APIError{401: "amnezia_denied", 402: "amnezia_confirm", 408: "amnezia_network", 409: "amnezia_limit", 422: "amnezia_response", 429: "amnezia_rate", 501: "amnezia_version", 500: "amnezia_response"} {
		a.post = func(context.Context, string, []byte, gateway.PostOptions) (gateway.Response, error) {
			return gateway.Response{Body: []byte(fmt.Sprintf(`{"http_status":%d,"message":"private"}`, code))}, nil
		}
		if _, err := a.Info(context.Background()); err != want {
			t.Fatalf("status %d: %v", code, err)
		}
	}
}
func TestAPISeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dir", "seed")
	a, e := loadSeed(path)
	if e != nil {
		t.Fatal(e)
	}
	b, e := loadSeed(path)
	st, _ := os.Stat(path)
	if e != nil || !bytes.Equal(a, b) || len(a) != 32 || st.Mode().Perm() != 0600 {
		t.Fatal("unstable or public identity")
	}
	if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e = loadSeed(path); e == nil {
		t.Fatal("silently replaced damaged identity")
	}
}

func TestCountryRotation(t *testing.T) {
	c := []Country{{Code: "nl", Protocols: []string{"awg"}}, {Code: "no", Protocols: []string{"awg", "vless"}}, {Code: "de", Protocols: []string{"awg"}}}
	for _, tc := range [][3]string{{"nl", "awg", "no"}, {"no", "awg", "de"}, {"no", "vless", ""}, {"nl", "vless", "no"}, {"de", "other", ""}} {
		if got := nextCountry(c, tc[0], tc[1]); got != tc[2] {
			t.Fatalf("%v got %s", tc, got)
		}
	}
}
