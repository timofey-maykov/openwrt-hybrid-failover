package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/router"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
	"github.com/tmaykov/openwrt-hybrid-failover/openwrt"
)

func testPreview() setupPreview {
	return setupPreview{URL: "https://provider.example/sub", Result: subscription.Result{Links: []subscription.Link{{URI: "socks5://example.com:1080", Name: "North"}}}}
}

func TestSetupRouting(t *testing.T) {
	p := testPreview()
	if !isFactory([]byte(openwrt.DefaultConfig)) || isFactory([]byte(strings.Replace(openwrt.DefaultConfig, "awg0", "wg2", 1))) {
		t.Fatal("unexpected factory state")
	}
	raw, owned, err := setupConfig(p, setupInput{Services: []string{"claude"}, Domains: []string{"example.org"}, Devices: []string{"192.168.1.20"}})
	if err != nil || !json.Valid(owned) || !bytes.Contains(owned, []byte(p.Result.Links[0].URI)) || isFactory(raw) {
		t.Fatalf("config or ownership: %v", err)
	}
	cfg, err := uci.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Section("settings")
	if s.Get("subscription_update_interval", "") != "1d" || strings.Join(s.GetList("subscription_urls"), ",") != p.URL {
		t.Fatal("subscription settings")
	}
	pl, err := plan.CompilePlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.ValidatePlan(pl); err != nil {
		t.Fatal(err)
	}
	if pl.Sections[0].DirectWhenDown || !pl.Sections[0].ListBased {
		t.Fatal("unexpected direct fallback or catch-all")
	}
	r, err := router.New(pl, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ ip, domain, want string }{
		{"192.168.1.20", "claude.ai", plan.OutboundTag("glob")},
		{"192.168.1.20", "www.example.org", plan.OutboundTag("glob")},
		{"192.168.1.21", "claude.ai", plan.DirectTag},
		{"192.168.1.21", "example.org", plan.DirectTag},
		{"192.168.1.20", "other.example", plan.DirectTag},
	} {
		tag, err := r.Route(plan.ConnMeta{SrcIP: tc.ip, Domain: tc.domain})
		if err != nil || tag != tc.want {
			t.Errorf("%+v: got %q, %v", tc, tag, err)
		}
	}
}

func TestSetupInvalidSelection(t *testing.T) {
	for _, in := range []setupInput{
		{}, {Services: []string{"unknown"}}, {Services: []string{"claude", "claude"}},
		{Domains: []string{"bad\nsite.org"}}, {Domains: []string{"1.1.1.1"}},
		{Domains: []string{"*.example.org"}}, {Domains: []string{"example.org"}, Devices: []string{"0.0.0.0/0"}},
	} {
		if _, _, err := setupConfig(testPreview(), in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	p := testPreview()
	p.URL = "https://example.org/'\noption enabled '0"
	if _, _, err := setupConfig(p, setupInput{Services: []string{"youtube"}}); err == nil {
		t.Fatal("invalid subscription URL")
	}
	p.URL = ""
	raw, owned, err := setupConfig(p, setupInput{Services: []string{"youtube"}, Direct: true})
	if err != nil || len(owned) > 0 || bytes.Contains(raw, []byte("config user_list")) || !bytes.Contains(raw, []byte("direct_when_down '1'")) {
		t.Fatal("single link with community service")
	}
	for _, n := range []string{"0", "11", "x"} {
		cfg, _ := uci.Parse(strings.Replace(string(raw), "urltest_failure_threshold '2'", "urltest_failure_threshold '"+n+"'", 1))
		if _, err := plan.CompilePlan(cfg); err == nil {
			t.Errorf("accepted failure threshold %s", n)
		}
	}
}

func TestSectionBalancePreservesPinnedService(t *testing.T) {
	p := testPreview()
	p.Result.Links = append(p.Result.Links, subscription.Link{URI: "socks5://west.example.org:1080", Name: "West"})
	raw, _, err := setupConfig(p, setupInput{Services: []string{"claude"}, Domains: []string{"example.org"}})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := uci.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Section("glob").Options["urltest_balance"] = "1"
	pl, err := plan.CompilePlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("\nconfig list_route 'pinned'\n\toption section 'glob'\n\tlist lists 'user:setup_claude'\n\toption channel '"+pl.Channels[1].ID+"'\n\toption on_down 'block'\n")...)
	cfg, err = uci.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Section("glob").Options["urltest_balance"] = "1"
	pl, err = plan.CompilePlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := outbound.NewRegistry(context.Background(), pl.Outbounds)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	r, err := router.New(pl, reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if x := r.Explain("claude.ai", false); x.Channel != "glob-2-out" || x.Binding != "pinned" {
		t.Fatal(x)
	}
	used := map[string]bool{}
	for i := 0; i < 60; i++ {
		host := fmt.Sprintf("test%d.example", i)
		tag := reg.Preview(plan.OutboundTag("glob"), host)
		if tag != reg.Preview(plan.OutboundTag("glob"), host) {
			t.Fatal("unstable site mapping")
		}
		used[tag] = true
	}
	if !used["glob-1-out"] || !used["glob-2-out"] {
		t.Fatal(used)
	}
}
