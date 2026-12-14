package subscription

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
)

func TestSubscriptionOriginsFollowManagedLinks(t *testing.T) {
	old := paths.SubscriptionState
	paths.SubscriptionState = filepath.Join(t.TempDir(), "state.json")
	t.Cleanup(func() { paths.SubscriptionState = old })
	const first = "hy2://private@192.0.2.20:443?sni=one.example#A"
	const variant = "hy2://private@192.0.2.20:443?sni=two.example#B"
	const manual = "hy2://private@192.0.2.20:443?sni=three.example#Manual"
	res, err := NewFetcher().Fetch([]string{serve(t, first+"\n"+first), serve(t, first+"\n"+variant+"\n"+manual)})
	if err != nil {
		t.Fatal(err)
	}
	_, owned := combineLinks([]string{manual}, res.URIs())
	if len(owned) != 2 {
		t.Fatal("manual link must not be imported")
	}
	saveOwnedState(ownedLinks{Section: "main", Links: owned, Origins: originsForLinks(owned, res.Links)})
	current := []string{variant, manual, first}
	got := LinkSources("main", current)
	want := map[int][]Origin{1: {{Number: 2}}, 3: {{Number: 1}, {Number: 2}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "private") || len(LinkSources("other", current)) != 0 {
		t.Fatal("leaked credentials or unrelated section")
	}
	saveOwned("main", owned)
	if len(LinkSources("main", current)) != 0 {
		t.Fatal("must not guess sources for old state")
	}
}

func TestProfileTitle(t *testing.T) {
	const title = "Моя подписка"
	for _, raw := range []string{title, "base64:" + base64.StdEncoding.EncodeToString([]byte(title)), "BASE64:" + base64.RawURLEncoding.EncodeToString([]byte(title))} {
		if profileTitle(raw) != title {
			t.Fatal("invalid title", raw)
		}
	}
	for _, raw := range []string{"https://example.org/private", "base64:***", "base64:" + base64.StdEncoding.EncodeToString([]byte("https://example.org/private"))} {
		if profileTitle(raw) != "" {
			t.Fatal("exposed invalid title")
		}
	}
}
