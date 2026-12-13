package cmd

import (
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/chanmetrics"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestRoutesKeepOriginalIndicesWithoutRuntime(t *testing.T) {
	pkg, err := uci.Parse(`config section 'glob'
 option connection_type 'proxy'
 option proxy_config_type 'urltest'
 list urltest_proxy_links 'vless://a@192.0.2.1:443?type=tcp'
 list urltest_proxy_links 'vless://a@192.0.2.1:443?type=ws'
 list urltest_proxy_links 'vless://b@192.0.2.2:443'
`)
	if err != nil {
		t.Fatal(err)
	}
	report := buildRoutesReport(pkg, engine.RuntimeSnapshot{}, chanmetrics.File{})
	if len(report) != 1 || len(report[0].Channels) != 2 || report[0].Channels[0].Index != 1 || report[0].Channels[1].Index != 3 {
		t.Fatalf("unexpected route positions: %+v", report)
	}
}
