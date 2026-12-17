package outbound

import (
	"encoding/base64"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func TestVLESSRelay(t *testing.T) {
	const outer = "vless://11111111-1111-1111-1111-111111111111@exit.example:443?type=tcp&hf_via="
	const inner = "vless://22222222-2222-2222-2222-222222222222@entry.example:443?type=xhttp"
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	build := func(raw string) (Handler, error) {
		return newVLESSHandler(plan.OutboundPlan{Tag: "test", Kind: plan.OutboundVLESS, ProxyURI: raw})
	}
	h, err := build(outer + enc(inner))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	relay, ok := h.(*vlessHandler).via.(*vlessHandler)
	if !ok || relay.transport.kind != "xhttp" || relay.server.Fqdn != "entry.example" {
		t.Fatal("relay not configured")
	}
	for _, raw := range []string{outer, outer + "!", outer + enc(outer+enc(inner)), outer + enc(inner) + "&hf_via=bad"} {
		if _, err := build(raw); err == nil {
			t.Fatal("invalid relay accepted")
		}
	}
}
