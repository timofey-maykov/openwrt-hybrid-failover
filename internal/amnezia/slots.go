package amnezia

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

const MaxSlots = 7

// Slot one retains the installation and transport keys used before multi-profile support.
func slotURL(raw string, slot int) string {
	if slot <= 1 {
		return raw
	}
	return raw + "," + strconv.Itoa(slot)
}

func splitSlot(raw string) (string, int) {
	_, choice, _ := strings.Cut(raw, "#hf=")
	if strings.Count(choice, ",") == 2 {
		i := strings.LastIndexByte(raw, ',')
		if i+2 == len(raw) && raw[i+1] >= '2' && raw[i+1] <= '7' {
			return raw[:i], int(raw[i+1] - '0')
		}
	}
	return raw, 1
}

func (a Account) capacity(n int) bool {
	if n < 1 || n > MaxSlots || n > 1 && a.Max <= 0 {
		return false
	}
	needed := n
	for _, s := range a.Slots {
		if s <= n {
			needed--
		}
	}
	return needed == 0 || a.Max <= 0 || a.Max-a.Active >= needed
}

// First country is explicit. Unspecified positions use remaining compatible countries.
func (a Account) Choices(key, proto string, n int, countries []string) ([]string, error) {
	if !a.capacity(n) {
		return nil, APIError("amnezia_limit")
	}
	if len(countries) < 1 || len(countries) > n {
		return nil, APIError("amnezia_country")
	}
	used := map[string]bool{}
	var available []string
	for _, c := range a.Countries {
		if slices.Contains(c.Protocols, proto) {
			available = append(available, c.Code)
		}
	}
	var urls []string
	for i := 0; i < n; i++ {
		cc := ""
		if i < len(countries) {
			cc = countries[i]
		}
		if cc == "" && i > 0 {
			for _, v := range available {
				if !used[v] && !slices.Contains(countries, v) {
					cc = v
					break
				}
			}
		}
		if used[cc] || !slices.Contains(available, cc) {
			return nil, APIError("amnezia_country")
		}
		used[cc] = true
		u, e := SubscriptionURL(key, cc, proto)
		if e != nil {
			return nil, e
		}
		urls = append(urls, slotURL(u, i+1))
	}
	return urls, nil
}

// Revoke only a registered installation derived from this router's seed.
func Release(ctx context.Context, raw string) error {
	// A reload may interrupt DNS or lose the acknowledgement. Recheck ownership
	// before every retry so a successful revoke is never repeated.
	for attempt := 0; ; attempt++ {
		err := releaseOnce(ctx, raw)
		if err != APIError("amnezia_network") && err != APIError("amnezia_response") || attempt >= 2 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 2 * time.Second):
		}
	}
}

func releaseOnce(ctx context.Context, raw string) error {
	raw, slot := splitSlot(raw)
	key, choice, _ := strings.Cut(raw, "#hf=")
	cc, p, _ := strings.Cut(choice, ",")
	a, e := ParseAccessKey(key)
	if e != nil || !countryCode(cc) || !protocolOK(p) {
		return APIError("amnezia_api")
	}
	a.slot = slot
	info, e := a.Info(ctx)
	if e != nil || !info.Registered {
		return e
	}
	_, e = a.request(ctx, "revoke_config", map[string]any{"server_country_code": cc})
	if e != nil {
		return e
	}
	info, e = a.Info(ctx)
	if e == nil && info.Registered {
		return APIError("amnezia_response")
	}
	return e
}

// Group returns the contiguous, ordered slots for one configured subscription.
func Group(urls []string, index int) (string, string, []string, error) {
	bad := APIError("amnezia_duplicate")
	if index < 0 || index >= len(urls) {
		return "", "", nil, bad
	}
	key, _, _ := strings.Cut(urls[index], "#hf=")
	if _, e := ParseAccessKey(key); e != nil {
		return "", "", nil, bad
	}
	var countries []string
	proto := ""
	for i, u := range urls {
		if !strings.HasPrefix(u, key+"#hf=") {
			continue
		}
		base, slot := splitSlot(u)
		_, v, _ := strings.Cut(base, "#hf=")
		cc, p, _ := strings.Cut(v, ",")
		if slot != len(countries)+1 || i != index+len(countries) || !protocolOK(p) || !countryCode(cc) || proto != "" && p != proto {
			return "", "", nil, bad
		}
		proto = p
		countries = append(countries, cc)
	}
	if len(countries) == 0 {
		return "", "", nil, bad
	}
	return key, proto, countries, nil
}
