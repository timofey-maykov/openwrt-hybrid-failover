package plan_test

import (
	"slices"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/control"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestExcludedBindings(t *testing.T) {
	for _, policy := range []string{"pool", "tunnel", "direct", "block"} {
		t.Run(policy, func(t *testing.T) {
			pkg, err := uci.Parse(sprintf(bindingsConf, "placeholder"))
			if err != nil {
				t.Fatal(err)
			}
			sec := pkg.Section("main")
			id := channels.List(sec)[0].ID
			r := pkg.Section("r_work")
			r.Options["channel"] = id
			r.Options["on_down"] = policy
			sec.Options["urltest_balance"] = "1"
			ctrl := control.New()
			p, err := plan.CompilePlan(pkg)
			if err != nil {
				t.Fatal(err)
			}
			ctrl.BindPlan(p)
			if err = ctrl.SwitchOutbound("main", "main-1-out"); err != nil {
				t.Fatal(err)
			}
			sec.Lists["excluded_channels"] = []string{id}
			p, err = plan.CompilePlan(pkg)
			if err != nil {
				t.Fatal(err)
			}
			ctrl.BindPlan(p)
			if ctrl.ActiveTag("main") != "main-urltest-out" || ctrl.SwitchOutbound("main", "main-1-out") == nil {
				t.Fatal("stale manual override")
			}
			if !p.Channels[0].Excluded || p.Channels[1].Excluded {
				t.Fatal("channel state")
			}
			for _, ob := range p.Outbounds {
				if ob.Default == "main-1-out" || slices.Contains(ob.Members, "main-1-out") {
					t.Fatal("excluded member", ob.Tag)
				}
				if ob.Kind == plan.OutboundURLTest && (!slices.Equal(ob.URLTest.ProbeOnly, []string{"main-1-out"}) || !ob.URLTest.Balance || !slices.Equal(ob.Members, []string{"main-2-out"})) {
					t.Fatal(ob)
				}
			}
			b := p.Bindings[0]
			expected := map[string]string{"pool": "main-out", "direct": plan.DirectTag, "block": "", "tunnel": plan.BindingTag("main", "r_work")}
			if b.Missing || b.OutboundTag != expected[policy] {
				t.Fatalf("%+v", b)
			}
			found := false
			for _, rule := range p.Routes {
				if rule.Binding == "r_work" {
					found = true
					if rule.Reject != (policy == "block") {
						t.Fatal(rule)
					}
				}
			}
			if !found {
				t.Fatal("dropped rule")
			}
		})
	}
}

func TestExcludedVPNAndMetricLabels(t *testing.T) {
	pkg, err := uci.Parse(`
config settings 'settings'
config section 'home'
	option connection_type 'vpn'
	option interface 'wg0'
	option failover_vpn_enabled '1'
	list failover_proxy_links 'socks5://one.test:1080'
	list failover_proxy_links 'socks5://two.test:1080'
`)
	if err != nil {
		t.Fatal(err)
	}
	sec := pkg.Section("home")
	list := channels.List(sec)
	sec.Lists["excluded_channels"] = []string{list[1].ID}
	sec.Lists["channel_names"] = []string{list[1].ID + "=West", list[2].ID + "=https://example.test/sub/private"}
	for _, enabled := range []string{"0", "1"} {
		pkg.Section("settings").Options["metrics_names"] = enabled
		p, err := plan.CompilePlan(pkg)
		if err != nil {
			t.Fatal(err)
		}
		for _, ob := range p.Outbounds {
			if slices.Contains(ob.Members, "home-1-out") {
				t.Fatal(ob)
			}
			if ob.Kind == plan.OutboundURLTest && !slices.Equal(ob.URLTest.ProbeOnly, []string{"home-1-out"}) {
				t.Fatal(ob)
			}
		}
		if p.Channels[2].MetricName != "" || (p.Channels[1].MetricName == "West") != (enabled == "1") {
			t.Fatal("label policy")
		}
	}
}
