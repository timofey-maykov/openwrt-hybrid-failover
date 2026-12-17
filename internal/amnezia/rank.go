package amnezia

import (
	"context"
	"math/rand"
	"slices"
	"time"
)

type Measurement struct {
	Country string `json:"country"`
	MS      int    `json:"ms"`
}

// Select measures a bounded sample through one of the requested installations.
// The caller fetches the winning profiles again because issuing a new country
// can invalidate an earlier profile for that same installation.
func (a Account) Select(ctx context.Context, key, proto string, n int, choices []string, probe func(context.Context, string) (int, error)) ([]string, []Measurement, error) {
	if !a.capacity(n) {
		return nil, nil, APIError("amnezia_limit")
	}
	if len(choices) > n {
		return nil, nil, APIError("amnezia_country")
	}
	cc := make([]string, n)
	copy(cc, choices)
	slot := slices.Index(cc, "")
	if slot < 0 {
		urls, e := a.Choices(key, proto, n, cc)
		return urls, nil, e
	}
	api, e := ParseAccessKey(key)
	if e != nil {
		return nil, nil, APIError("amnezia_api")
	}
	api.slot = slot + 1
	a.Registered = slices.Contains(a.Slots, api.slot)
	var last string
	measure := func(country string) (int, error) {
		last = slotURL(key+"#hf="+country+","+proto, api.slot)
		uri, e := api.profile(ctx, a, country, proto)
		if e != nil {
			return 0, e
		}
		return probe(ctx, uri)
	}
	ranked, err := a.rank(ctx, proto, cc, measure)
	if err != nil {
		if last != "" && !a.Registered {
			cleanup, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			if Release(cleanup, last) != nil {
				return nil, nil, APIError("amnezia_cleanup")
			}
		}
		return nil, nil, err
	}
	urls, e := a.Choices(key, proto, n, cc)
	return urls, ranked, e
}

func (a Account) rank(ctx context.Context, proto string, cc []string, measure func(string) (int, error)) ([]Measurement, error) {
	var pool []string
	for _, c := range a.Countries {
		if countryCode(c.Code) && slices.Contains(c.Protocols, proto) && !slices.Contains(pool, c.Code) {
			pool = append(pool, c.Code)
		}
	}
	need := 0
	for _, s := range cc {
		if s == "" {
			need++
			continue
		}
		i := slices.Index(pool, s)
		if i < 0 {
			return nil, APIError("amnezia_country")
		}
		pool = slices.Delete(pool, i, i+1)
	}
	if need == 0 {
		return nil, nil
	}
	if len(pool) < need {
		return nil, APIError("amnezia_country")
	}
	var results []Measurement
	// Sample across the list rather than favouring its first entries.
	limit := min(len(pool), need+4)
	offset := rand.Intn(len(pool))
	for i := 0; i < limit; i++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		code := pool[(offset+i*len(pool)/limit)%len(pool)]
		ms, err := measure(code)
		if err != nil {
			if err == APIError("amnezia_country") || err == APIError("amnezia_response") {
				continue
			}
			return nil, err
		}
		if ms > 0 {
			results = append(results, Measurement{code, ms})
		}
	}
	if len(results) < need {
		return nil, APIError("amnezia_slow")
	}
	slices.SortStableFunc(results, func(a, b Measurement) int { return a.MS - b.MS })
	j := 0
	for i := range cc {
		if cc[i] == "" {
			cc[i] = results[j].Country
			j++
		}
	}
	return results[:need], nil
}
