package outbound

import (
	"context"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func TestReplaceVLESSIsAtomic(t *testing.T) {
	ob := plan.OutboundPlan{Tag: "a", Kind: plan.OutboundVLESS, ProxyURI: "vless://11111111-1111-1111-1111-111111111111@a.example.com:443?encryption=none"}
	reg, err := NewRegistry(context.Background(), []plan.OutboundPlan{ob, {Tag: "other", Kind: plan.OutboundDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	old, _ := reg.Handler("a")
	other, _ := reg.Handler("other")
	ob.ProxyURI = "vless://11111111-1111-1111-1111-111111111111@a.example.com:8443?encryption=none"
	bad := ob
	bad.Tag = "other"
	if reg.ReplaceVLESS([]plan.OutboundPlan{ob, bad}) {
		t.Fatal("replaced a non-VLESS channel")
	}
	if got, _ := reg.Handler("a"); got != old {
		t.Fatal("partial update")
	}
	if !reg.ReplaceVLESS([]plan.OutboundPlan{ob}) {
		t.Fatal("rotation failed")
	}
	now, _ := reg.Handler("a")
	prev, curr := old.(*countingHandler), now.(*countingHandler)
	if prev.Handler.(*vlessHandler).server.Port != 443 || curr.Handler.(*vlessHandler).server.Port != 8443 || prev.ctr != curr.ctr {
		t.Fatal("old handler changed or counter lost")
	}
	if got, _ := reg.Handler("other"); got != other {
		t.Fatal("unrelated channel was replaced")
	}
}

func TestExtractHostPort(t *testing.T) {
	if got := extractHostPort("https://www.gstatic.com/generate_204"); got != "www.gstatic.com:443" {
		t.Fatalf("generate_204: got %q", got)
	}
	if got := extractHostPort("http://1.1.1.1"); got != "1.1.1.1:80" {
		t.Fatalf("http host: got %q", got)
	}
}

func TestPickURLTestMemberTolerance(t *testing.T) {
	p := plan.OutboundPlan{
		Members: []string{"a", "b", "c"},
		URLTest: &plan.URLTestPlan{Tolerance: 50},
	}
	delays := map[string]int{"a": 200, "b": 180, "c": 500}
	if got := pickURLTestMember(p, delays, "a"); got != "a" {
		t.Fatalf("within tolerance keep current: got %q", got)
	}
	delays = map[string]int{"a": 300, "b": 100, "c": 500}
	if got := pickURLTestMember(p, delays, "a"); got != "b" {
		t.Fatalf("switch to faster: got %q want b", got)
	}
}
