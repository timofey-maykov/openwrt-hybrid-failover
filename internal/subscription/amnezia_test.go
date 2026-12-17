package subscription

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
)

func TestAmneziaDuplicateBeforeFetch(t *testing.T) {
	key := func(token, proto string) string {
		buf := bytes.NewBuffer(make([]byte, 4))
		w := zlib.NewWriter(buf)
		w.Write([]byte(`{"api_config":{"service_type":"amnezia-premium","service_protocol":"` + proto + `","user_country_code":"de"},"auth_data":{"api_key":"` + token + `"}}`))
		w.Close()
		return "vpn://" + base64.RawURLEncoding.EncodeToString(buf.Bytes()) + "#hf=de," + proto
	}
	a, b := key("one", "awg"), key("one", "vless")
	if _, err := NewFetcher().Fetch([]string{a, b}); err != amnezia.APIError("amnezia_duplicate") {
		t.Fatal(err)
	}
	if err := CheckAmneziaKeys([]string{a, key("two", "awg")}); err != nil {
		t.Fatal(err)
	}
}

func TestProfileURLsKeepOrderAndDuplicates(t *testing.T) {
	raw := []string{"", "https://one", "  ", "https://two", "https://one"}
	got := ProfileURLs(raw)
	if len(got) != 3 || got[0] != raw[1] || got[1] != raw[3] || got[2] != raw[4] || raw[0] != "" {
		t.Fatal(got)
	}
}
