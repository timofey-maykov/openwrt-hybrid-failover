package subscription

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/netfetch"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/secrets"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/validation"
)

type Fetcher struct {
	HTTP     *http.Client
	Identity ClientIdentity
	// FallbackClients is lazy: a successful direct download never contacts the engine.
	FallbackClients func(context.Context) []*http.Client
}

func NewFetcher() *Fetcher {
	return &Fetcher{HTTP: &http.Client{Timeout: 15 * time.Second}, Identity: DefaultIdentity(), FallbackClients: netfetch.SubscriptionClients}
}

// Link is one server from a subscription. Name is what the panel called it
// (the #fragment of the entry), empty when it gave none.
type Link struct {
	URI     string
	Name    string
	Origins []Origin
}

// Source describes one subscription URL after a fetch: what the panel said
// about itself in the response headers and how the fetch went. The URL is
// masked, so the struct can be stored and shown.
type Source struct {
	URL        string `json:"url"`
	Title      string `json:"title,omitempty"`
	SupportURL string `json:"support_url,omitempty"`
	// Expire is the Unix time the panel reports in Subscription-Userinfo, 0 when none.
	Used    *uint64 `json:"used,omitempty"`
	Total   uint64  `json:"total,omitempty"`
	Expire  int64   `json:"expire,omitempty"`
	Servers int     `json:"servers"`
	Error   string  `json:"error,omitempty"`
}

// Result is what a refresh learned from every configured URL.
type Result struct {
	Links   []Link
	Sources []Source
}

// URIs are the links alone, in order.
func (r Result) URIs() []string {
	out := make([]string, 0, len(r.Links))
	for _, l := range r.Links {
		out = append(out, l.URI)
	}
	return out
}

// FetchURLs returns the usable links of every URL. It fails on the first URL
// that cannot be fetched, like a cron job should.
func (f *Fetcher) FetchURLs(urls []string) ([]string, error) {
	res, err := f.Fetch(urls)
	if err != nil {
		return nil, err
	}
	return res.URIs(), nil
}

// Fetch reads every URL. A URL that fails ends the fetch with an error, but
// the Sources collected so far (the failed one included, with its Error set)
// are returned with it, so the caller can record what happened.
func (f *Fetcher) Fetch(urls []string) (Result, error) {
	return f.FetchContext(context.Background(), urls)
}

// FetchContext bounds the entire refresh, not each URL separately: callers such
// as the bot must have time left to apply the result before their RPC expires.
func (f *Fetcher) FetchContext(ctx context.Context, urls []string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	seen := map[string]int{}
	var res Result
	urls = NormalizeURLs(urls)
	if err := CheckAmneziaKeys(urls); err != nil {
		return res, err
	}
	for i, u := range urls {
		src, entries, err := f.fetchOne(ctx, u)
		if err != nil {
			src.Error = err.Error()
			res.Sources = append(res.Sources, src)
			return res, err
		}
		origin := Origin{Number: i + 1, Title: src.Title}
		for _, raw := range entries {
			link, ok := usableLink(raw)
			if !ok {
				continue
			}
			key := linkKey(link.URI)
			if index, dup := seen[key]; dup {
				existing := &res.Links[index]
				if existing.Origins[len(existing.Origins)-1].Number != origin.Number {
					existing.Origins = append(existing.Origins, origin)
				}
				continue
			}
			seen[key] = len(res.Links)
			link.Origins = []Origin{origin}
			res.Links = append(res.Links, link)
			src.Servers++
		}
		res.Sources = append(res.Sources, src)
	}
	if len(res.Links) == 0 {
		return res, fmt.Errorf("subscription has no supported links")
	}
	return res, nil
}

// Labels and query order can vary across feeds. Retain all transport,
// authentication and TLS parameters, including repeated query values.
func linkKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	switch u.Scheme {
	case "vless", "trojan", "ss", "socks4", "socks4a", "socks5", "hy2", "hysteria2":
	default:
		return raw
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return raw
	}
	u.Fragment, u.RawFragment = "", ""
	u.RawQuery = q.Encode()
	u.ForceQuery = false
	if u.Scheme == "hy2" {
		u.Scheme = "hysteria2"
	}
	return u.String()
}

// usableLink converts an entry to what the router can use and keeps the
// panel's name for it.
func usableLink(raw string) (Link, bool) {
	if providerNotice([]string{raw}) != "" {
		return Link{}, false
	}
	// Only the scheme is case-insensitive. Preserve the encoded payload.
	if prefix, payload, ok := strings.Cut(raw, "://"); ok && (strings.EqualFold(prefix, "vpn") || strings.EqualFold(prefix, "amneziawg")) {
		raw = strings.ToLower(prefix) + "://" + payload
	}
	if strings.HasPrefix(raw, "vpn://") {
		if _, err := amnezia.DecodeVPNURI(raw); errors.Is(err, amnezia.ErrAPIKey) {
			return Link{}, false
		}
	}
	name := channels.LinkName(raw)
	if amnezia.IsConfURI(raw) {
		conv, err := amnezia.ConfURIToAWG2(raw)
		if err != nil {
			return Link{}, false
		}
		raw = conv
	}
	if err := validation.ValidateProxyURI(raw); err != nil {
		return Link{}, false
	}
	return Link{URI: raw, Name: name}, true
}

// FetchOne returns the raw entries of one subscription.
func (f *Fetcher) FetchOne(subURL string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	_, entries, err := f.fetchOne(ctx, subURL)
	return entries, err
}

func (f *Fetcher) fetchOne(ctx context.Context, subURL string) (Source, []string, error) {
	if strings.HasPrefix(subURL, "vpn://") {
		link, title, expire, err := amnezia.FetchSubscription(ctx, subURL)
		src := Source{URL: secrets.MaskURL(subURL), Title: title, Expire: expire}
		if err != nil {
			return src, nil, err
		}
		if _, ok := usableLink(link); !ok {
			return src, nil, amnezia.APIError("amnezia_response")
		}
		return src, []string{link}, nil
	}

	if err := validateSubscriptionURL(subURL); err != nil {
		// A missing scheme also prevents MaskURL from recognizing the token.
		return Source{URL: "[invalid subscription URL]"}, nil, err
	}
	if err := ctx.Err(); err != nil {
		return Source{URL: secrets.MaskURL(subURL)}, nil, err
	}
	src, entries, err := f.fetchRoute(ctx, f.HTTP, subURL)
	if err == nil && supportedEntries(entries) {
		return src, entries, nil
	}
	if err == nil {
		err = fmt.Errorf("subscription has no supported links: %s", src.URL)
	}
	if f.FallbackClients == nil || ctx.Err() != nil {
		return src, nil, err
	}
	clients := f.FallbackClients(ctx)
	defer func() {
		for _, client := range clients {
			client.CloseIdleConnections()
		}
	}()
	for _, client := range clients {
		if ctx.Err() != nil {
			break
		}
		next, links, retryErr := f.fetchRoute(ctx, client, subURL)
		if retryErr == nil && supportedEntries(links) {
			return next, links, nil
		}
	}
	// Keep the panel's original reason (for example an expired subscription),
	// rather than replacing it with the last failed tunnel's transport error.
	return src, nil, err
}

func supportedEntries(entries []string) bool {
	for _, entry := range entries {
		if _, ok := usableLink(entry); ok {
			return true
		}
	}
	return false
}

// responseError means the panel answered, but its chosen client format did
// not provide usable servers. Network/body-read errors skip UA negotiation and
// go straight to the next tunnel, keeping blocked WAN attempts bounded.
type responseError struct{ error }

func (e responseError) Unwrap() error { return e.error }

// HTTPError lets the wizard report a status without exposing the URL or body.
type HTTPError struct {
	Code int
	error
}

func (f *Fetcher) fetchRoute(ctx context.Context, client *http.Client, subURL string) (Source, []string, error) {
	var first Source
	var firstErr error
	for _, agent := range f.Identity.userAgents() {
		src, entries, err := fetchWithClient(ctx, client, subURL, f.Identity.headers(agent))
		if err == nil && supportedEntries(entries) {
			return src, entries, nil
		}
		if err == nil {
			err = responseError{fmt.Errorf("subscription has no supported links: %s", src.URL)}
		}
		if firstErr == nil {
			first, firstErr = src, err
		}
		var response responseError
		if ctx.Err() != nil || !errors.As(err, &response) {
			break
		}
	}
	return first, nil, firstErr
}

func fetchWithClient(ctx context.Context, client *http.Client, subURL string, headers http.Header) (Source, []string, error) {
	src := Source{URL: secrets.MaskURL(subURL)}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(subURL), nil)
	if err != nil {
		return src, nil, errors.New(secrets.MaskSecrets(err.Error()))
	}
	req.Header = headers.Clone()
	resp, err := client.Do(req)
	if err != nil {
		// net/http puts the whole URL, token included, into its errors.
		return src, nil, errors.New(secrets.MaskSecrets(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return src, nil, errors.New(secrets.MaskSecrets(err.Error()))
	}
	if len(body) > 4<<20 {
		return src, nil, fmt.Errorf("subscription exceeds 4 MiB: %s", src.URL)
	}
	if resp.StatusCode/100 != 2 {
		err := &HTTPError{resp.StatusCode, fmt.Errorf("%s: %s", src.URL, httpStatusText(resp.StatusCode, body))}
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotAcceptable, http.StatusUnsupportedMediaType:
			return src, nil, responseError{err}
		}
		return src, nil, err
	}
	src.Title = profileTitle(resp.Header.Get("Profile-Title"))
	src.SupportURL = strings.TrimSpace(resp.Header.Get("Support-Url"))
	header := resp.Header.Get("Subscription-Userinfo")
	src.Expire = parseExpire(header)
	src.Used, src.Total = trafficQuota(header)

	entries, err := parseSubscription(body)
	if err != nil {
		return src, nil, responseError{err}
	}
	if len(entries) == 0 {
		return src, nil, responseError{fmt.Errorf("subscription empty: %s", src.URL)}
	}
	if notice := providerNotice(entries); notice != "" {
		return src, nil, responseError{fmt.Errorf("subscription provider: %s (no server configurations returned)", secrets.MaskSecrets(notice))}
	}
	return src, entries, nil
}

// httpStatusText names a failed status; a panel's plain-text body (first line)
// usually says why, for example that the subscription has expired.
func httpStatusText(code int, body []byte) string {
	msg := fmt.Sprintf("HTTP %d", code)
	first := strings.TrimSpace(strings.SplitN(string(body), "\n", 2)[0])
	if first != "" && !strings.HasPrefix(first, "<") && len(first) <= 120 {
		msg += ": " + first
	}
	return msg
}

// parseExpire reads expire=<unix> out of a Subscription-Userinfo header.
func parseExpire(h string) int64 {
	for _, part := range strings.Split(h, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || strings.TrimSpace(k) != "expire" {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err == nil && n > 0 {
			return n
		}
	}
	return 0
}

// Preserve an explicit zero but never report unknown traffic as zero.
func trafficQuota(header string) (*uint64, uint64) {
	fields := make(map[string]uint64)
	for _, part := range strings.Split(header, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		if err == nil {
			fields[strings.ToLower(strings.TrimSpace(k))] = n
		}
	}
	up, u := fields["upload"]
	down, d := fields["download"]
	if !u && !d || up+down < up {
		return nil, fields["total"]
	}
	used := up + down
	return &used, fields["total"]
}
