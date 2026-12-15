package cmd

import (
	"slices"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/chanmetrics"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/failover"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestChannelChange(t *testing.T) {
	pkg, err := uci.Parse(`
config settings 'settings'
config section 'main'
	option connection_type 'proxy'
	option proxy_config_type 'urltest'
	list urltest_proxy_links 'socks5://one.test:1080#First'
	list urltest_proxy_links 'socks5://two.test:1080#Second'
	list excluded_channels 'deadbeef'
`)
	if err != nil {
		t.Fatal(err)
	}
	sec := pkg.Section("main")
	a, b := channels.ID("socks5://one.test:1080"), channels.ID("socks5://two.test:1080")
	if _, err = channelChange(pkg, "main", "invalid", true); err == nil {
		t.Fatal("accepted unknown channel")
	}
	ch, err := channelChange(pkg, "main", a, true)
	if err != nil || len(ch) != 1 || ch[0].Key != "hybrid-failover.main.excluded_channels" || !slices.Equal(ch[0].After.List, []string{"deadbeef", a}) {
		t.Fatalf("%v %+v", err, ch)
	}
	if ch, err = channelChange(pkg, "main", a, true); err != nil || len(ch) != 0 {
		t.Fatal("retry must be idempotent")
	}
	sec.Lists["urltest_proxy_links"] = []string{"socks5://two.test:1080#West", "socks5://one.test:1080#Renamed"}
	if _, err = channelChange(pkg, "main", b, true); err == nil || err.Error() != "last_channel" {
		t.Fatal(err)
	}
	rs := buildRoutesReport(pkg, engine.RuntimeSnapshot{}, chanmetrics.File{})[0]
	if rs.Channels[0].Excluded || !rs.Channels[1].Excluded || !rs.Channels[1].CanExclude {
		t.Fatalf("%+v", rs)
	}
	if failover.ValidateSelectorMember(pkg, "main", "main-2-out") == nil || failover.ValidateSelectorMember(pkg, "main", "main-1-out") != nil {
		t.Fatal("manual selector ignored exclusion")
	}
	if _, err = channelChange(pkg, "main", a, false); err != nil || !slices.Equal(sec.GetList("excluded_channels"), []string{"deadbeef"}) {
		t.Fatal(err)
	}
	sec.Lists["urltest_proxy_links"] = []string{"socks5://one.test:1080#one", "socks5://one.test:1080#alias"}
	if _, err = channelChange(pkg, "main", a, true); err == nil {
		t.Fatal("duplicate transport counted as another channel")
	}
}
