package amnezia

import (
	"context"
	"slices"
	"testing"
)

func TestRankCountries(t *testing.T) {
	a := Account{Max: 7}
	for _, cc := range []string{"fi", "de", "nl", "no", "at", "us"} {
		a.Countries = append(a.Countries, Country{Code: cc, Protocols: []string{"awg"}})
	}
	a.Countries = append(a.Countries, Country{Code: "fr", Protocols: []string{"vless"}})
	cc := []string{"", "no", ""}
	ms := map[string]int{"fi": 900, "de": 0, "nl": 101, "at": 50, "us": 500}
	selected, e := a.rank(context.Background(), "awg", cc, func(country string) (int, error) {
		v, ok := ms[country]
		if !ok {
			t.Fatal("manual or incompatible profile probed")
		}
		return v, nil
	})
	if e != nil || !slices.Equal(cc, []string{"at", "no", "nl"}) || len(selected) != 2 || selected[0].MS != 50 {
		t.Fatal(cc, selected, e)
	}
	if _, err := a.rank(context.Background(), "awg", []string{""}, func(string) (int, error) { return 0, nil }); err != APIError("amnezia_slow") {
		t.Fatal(err)
	}
	if _, err := a.rank(context.Background(), "awg", []string{"no", "no", ""}, func(string) (int, error) { t.Fatal("issued before validation"); return 0, nil }); err != APIError("amnezia_country") {
		t.Fatal(err)
	}
	manual := []string{"nl", "no"}
	urls, measured, e := a.Select(context.Background(), apiFixture(t, testKeyJSON), "awg", 2, manual, nil)
	if e != nil || len(measured) != 0 || len(urls) != 2 {
		t.Fatal("manual mode")
	}
}
