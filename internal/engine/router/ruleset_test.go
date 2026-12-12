package router

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func TestLoadDomainsEmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadDomains(plan.RuleSet{Kind: "domains", Path: path})
	if err != nil {
		t.Fatalf("empty ruleset must not fail engine start: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestLoadDomainsInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadDomains(plan.RuleSet{Kind: "domains", Path: path})
	if err != nil {
		t.Fatalf("invalid ruleset must not fail engine start: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestLoadDomainsValid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ok.json")
	body := `{"version":3,"rules":[{"domain_suffix":["t.me","telegram.org"]}]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadDomains(plan.RuleSet{Kind: "domains", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "t.me" || got[1] != "telegram.org" {
		t.Fatalf("got %v", got)
	}
}

func TestCachedFakeIPUsesNewRulesAfterReload(t *testing.T) {
	var cache FakeIPCache
	makeRouter := func(cidr, tag string) *Router {
		t.Helper()
		p := &plan.Plan{
			DNS: plan.DNSPlan{FakeIPRange: cidr},
			Routes: []plan.RouteRule{
				{DomainSuffix: []string{"googlevideo.com"}, OutboundTag: tag},
				{DomainSuffix: []string{"googlevideo.com", "example.com"}, OutboundTag: "general"},
			},
		}
		r, err := cache.NewRouter(p, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	const host = "rr1.googlevideo.com"
	first := makeRouter(plan.FakeIPRange, "old")
	ip, ok := first.ResolveFakeIP(host)
	if !ok {
		t.Fatal("no video address")
	}
	next := makeRouter(plan.FakeIPRange, "finland")
	if other, ok := next.ResolveFakeIP("example.com"); !ok || other == ip {
		t.Fatalf("cached IP reused: %s", other)
	}
	meta := plan.ConnMeta{DstIP: ip, DstPort: 443}
	if got := next.dialTarget(meta); got != host+":443" {
		t.Fatalf("cached address points to %q", got)
	}
	if tag, err := next.Route(meta); err != nil || tag != "finland" {
		t.Fatalf("cached address must use the new priority rule: %q %v", tag, err)
	}
	if again, ok := next.ResolveFakeIP(host); !ok || again != ip {
		t.Fatalf("address changed from %q to %q", ip, again)
	}
	if changed := makeRouter("198.19.0.0/16", "new"); changed.fakeIP == next.fakeIP {
		t.Fatal("a different address range requires a new store")
	}
}
