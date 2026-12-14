package probe_test

import (
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/probe"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestURLTestAWGAfterModeChange(t *testing.T) {
	for _, key := range []string{"urltest_proxy_links", "failover_proxy_links"} {
		pkg, err := uci.Parse("config section 'main'\n option connection_type 'proxy'\n option proxy_config_type 'urltest'\n list " + key + " 'awg2://example.org:443?private_key=fixture&public_key=fixture'\n")
		if err != nil {
			t.Fatal(err)
		}
		p, err := plan.CompilePlan(pkg)
		if err != nil {
			t.Fatal(err)
		}
		var expected string
		for _, ob := range p.Outbounds {
			if ob.Tag == "main-1-out" {
				expected = ob.BindIface
			}
		}
		if got := probe.BindIfaceForChannel("main", pkg.Section("main"), "main-1-out"); got == "" || got != expected {
			t.Errorf("%s: got %q, want %q", key, got, expected)
		}
	}
}
