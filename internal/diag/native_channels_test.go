package diag

import (
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/failover"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/singbox"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestChannelSelectedPinnedVsURLTestWinner(t *testing.T) {
	group := singbox.URLTestTag("main")
	hy2 := "main-2-out"
	awg := "main-3-out"
	if !channelSelected(hy2, group, hy2, group) {
		t.Fatal("urltest winner selected when selector is the group")
	}
	if channelSelected(awg, group, hy2, group) {
		t.Fatal("other member selected")
	}
	if !channelSelected(awg, awg, hy2, group) {
		t.Fatal("pinned member not selected")
	}
	if channelSelected(hy2, awg, hy2, group) {
		t.Fatal("urltest winner stays highlighted while selector is pinned elsewhere")
	}
}

func TestActiveFromController(t *testing.T) {
	states := []failover.SectionRuntime{{
		Section: "glob",
		Active:  singbox.URLTestTag("glob"),
	}}
	if got := activeFromController(states, "glob"); got != singbox.URLTestTag("glob") {
		t.Fatalf("got %q", got)
	}
}

func TestEnrichNativeReportSetsActiveOutbound(t *testing.T) {
	pkg, err := uci.Parse(`
config section 'glob'
	option connection_type 'vpn'
	option failover_vpn_enabled '1'
	option interface 'awg0'
	list failover_proxy_links 'hy2://user:pass@1.2.3.4:443'
`)
	if err != nil {
		t.Fatal(err)
	}
	sec := pkg.Section("glob")
	states := []failover.SectionRuntime{{
		Section: "glob",
		Active:  singbox.URLTestTag("glob"),
		Mode:    "backup",
	}}
	r := EnrichNativeReport(Report{EngineMode: "native"}, "glob", sec, states)
	if r.ActiveOutbound != singbox.URLTestTag("glob") {
		t.Fatalf("active_outbound: %q", r.ActiveOutbound)
	}
	if r.Failover == nil || r.Failover.SelectorNow != singbox.URLTestTag("glob") {
		t.Fatalf("failover: %+v", r.Failover)
	}
	if len(r.Channels) < 3 {
		t.Fatalf("channels: %d", len(r.Channels))
	}
}

func TestFailoverInfoURLTestPolicyIsFastest(t *testing.T) {
	pkg, err := uci.Parse(`
config section 'main'
	option connection_type 'proxy'
	option proxy_config_type 'urltest'
	list urltest_proxy_links 'hy2://user:pass@1.2.3.4:443'
`)
	if err != nil {
		t.Fatal(err)
	}
	info := failoverInfoFromSection("main", pkg.Section("main"))
	if info.Policy != "fastest" {
		t.Fatalf("policy=%q want fastest", info.Policy)
	}
}

func TestEnrichNativeReportPrefersControllerPolicy(t *testing.T) {
	pkg, err := uci.Parse(`
config section 'main'
	option connection_type 'proxy'
	option proxy_config_type 'urltest'
	list urltest_proxy_links 'hy2://user:pass@1.2.3.4:443'
`)
	if err != nil {
		t.Fatal(err)
	}
	states := []failover.SectionRuntime{{
		Section: "main",
		Policy:  "fastest",
		Mode:    "urltest",
		Active:  singbox.URLTestTag("main"),
	}}
	r := EnrichNativeReport(Report{EngineMode: "native"}, "main", pkg.Section("main"), states)
	if r.Failover == nil || r.Failover.Policy != "fastest" {
		t.Fatalf("failover policy: %+v", r.Failover)
	}
}

func TestHealthDoesNotSelectFastestProbe(t *testing.T) {
	const group = "main-urltest-out"
	r := Report{
		ActiveOutbound: group, Failover: &FailoverInfo{Section: "main", URLTestNow: "main-25-out"},
		Controller: []ControllerSection{{Section: "extra", Active: "extra-1-out"}, {Section: "main", Active: group, URLTestMember: "main-9-out"}},
		Channels: []ChannelStatus{
			{Name: group, Type: "urltest"},
			{Name: "main-9-out", DelayMs: 120, Available: true, Probed: true},
			{Name: "main-25-out", DelayMs: 85, Available: true, Selected: true, Probed: true},
		},
	}
	got := WithNativeSelection(r, "main")
	if !got.Channels[1].Selected || got.Channels[2].Selected || got.Failover.URLTestNow != "main-9-out" || got.Channels[0].DelayMs != 120 || !got.Channels[0].Available {
		t.Fatalf("health changed selection: %+v", got)
	}
	got.Controller[1].Active = "main-25-out"
	got = WithNativeSelection(got, "main")
	if got.Channels[1].Selected || !got.Channels[2].Selected || got.Channels[0].Selected || got.Failover.SelectorNow != "main-25-out" {
		t.Fatalf("lost pinned channel: %+v", got)
	}
}
