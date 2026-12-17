package amnezia

import (
	"slices"
	"strings"
	"testing"
)

func TestSevenProfiles(t *testing.T) {
	key := apiFixture(t, testKeyJSON)
	info := Account{Max: 7}
	codes := []string{"nl", "no", "de", "fi", "dk", "se", "at"}
	for _, code := range codes {
		info.Countries = append(info.Countries, Country{Code: code, Protocols: []string{"awg"}})
	}
	seen := map[string]bool{}
	for n := 1; n <= 7; n++ {
		urls, e := info.Choices(key, "awg", n, []string{"nl"})
		if e != nil || len(urls) != n || urls[0] != key+"#hf=nl,awg" {
			t.Fatal(n, e)
		}
		_, proto, cs, e := Group(urls, 0)
		if e != nil || proto != "awg" || !slices.Equal(cs, codes[:n]) {
			t.Fatal(n, e)
		}
		base, slot := splitSlot(urls[n-1])
		if slot != n || !strings.HasSuffix(base, ",awg") {
			t.Fatal(n)
		}
		a := API{token: "synthetic", seed: make([]byte, 32), slot: n}
		for _, id := range []string{a.uuid("installation"), a.uuid("vless"), string(a.privateKey())} {
			if seen[id] {
				t.Fatal("duplicate identity")
			}
			seen[id] = true
		}
	}
	info.Active = 7
	info.Slots = []int{1, 2, 3}
	for _, n := range []int{-1, 0, 4, 7, 8} {
		if info.capacity(n) {
			t.Fatal(n)
		}
	}
	if !info.capacity(3) {
		t.Fatal("reuse")
	}
	if _, e := info.Choices(key, "awg", 2, []string{"nl", "nl"}); e == nil {
		t.Fatal("duplicate country")
	}
	urls, e := info.Choices(key, "awg", 3, []string{"nl", "", "no"})
	if e != nil || !strings.HasSuffix(urls[1], "de,awg,2") {
		t.Fatal("manual reservation")
	}
}
