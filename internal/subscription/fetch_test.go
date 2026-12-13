package subscription

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const subConf = "[Interface]\nPrivateKey = cHJpdmF0ZS1rZXktZm9yLXRlc3RzLW9ubHktMDAwMDA=\nAddress = 10.78.0.2/32\nJc = 4\nS1 = 67\nS2 = 66\n" +
	"[Peer]\nPublicKey = c2VydmVyLXB1YmxpYy1rZXktZm9yLXRlc3RzLW9ubHkwMDA=\nAllowedIPs = 0.0.0.0/0, ::/0\nEndpoint = 192.0.2.10:41491\n"

func serve(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestFetchURLs_AmneziaWGEntries(t *testing.T) {
	entry := "amneziawg://" + base64.StdEncoding.EncodeToString([]byte(subConf)) + "#Latvia"
	// the whole subscription is base64 too, as panels send it
	url := serve(t, base64.StdEncoding.EncodeToString([]byte(entry+"\n"+entry+"\n")))

	links, err := NewFetcher().FetchURLs([]string{url})
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 {
		t.Fatalf("got %d links, want 1 (duplicates collapse): %v", len(links), links)
	}
	if !strings.HasPrefix(links[0], "awg2://192.0.2.10:41491?") {
		t.Fatalf("link was not converted to awg2://: %s", links[0])
	}
}

func TestFetchURLs_SkipsBrokenAmneziaWGEntry(t *testing.T) {
	url := serve(t, "amneziawg://!!!\nhy2://user:pass@192.0.2.20:443?sni=example.com\n")
	links, err := NewFetcher().FetchURLs([]string{url})
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || !strings.HasPrefix(links[0], "hy2://") {
		t.Fatalf("links = %v", links)
	}
}

func TestFetchURLs_NoSupportedLinksIsAnError(t *testing.T) {
	url := serve(t, "amneziawg://!!!\nnot-a-link://x\n")
	if _, err := NewFetcher().FetchURLs([]string{url}); err == nil {
		t.Fatal("a subscription without usable links must be an error, not an empty list")
	}
}

func TestFeedAliasesAndNotice(t *testing.T) {
	const first = "vless://id@example.org:443?type=xhttp&path=%2Fa&security=tls&sni=a.example#First"
	const alias = "vless://id@example.org:443?sni=a.example&security=tls&path=/a&type=xhttp#Another"
	const notice = "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1#Unsupported%20client"
	variants := []string{
		strings.Replace(first, "a.example", "b.example", 1),
		strings.Replace(first, "2Fa", "2Fb", 1),
		strings.Replace(first, "id@", "other@", 1),
		strings.Replace(first, ":443", ":444", 1),
		strings.Replace(first, "tls", "reality&pbk=test", 1),
	}
	urls := []string{serve(t, first+"\n"+notice), serve(t, alias+"\n"+strings.Join(variants, "\n"))}
	res, err := NewFetcher().Fetch(urls)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Links) != 1+len(variants) || res.Links[0].Name != "First" || res.Sources[0].Servers != 1 || res.Sources[1].Servers != len(variants) {
		t.Fatalf("wrong unique server count: %+v", res)
	}
	all, owned := combineLinks([]string{alias}, res.URIs())
	if len(all) != len(res.Links) || len(owned) != len(variants) || all[0] != alias {
		t.Fatal("manual channel was replaced or claimed")
	}
	if got := dropOwned(all, owned); len(got) != 1 || got[0] != alias {
		t.Fatal("refresh dropped a manual channel")
	}
}
