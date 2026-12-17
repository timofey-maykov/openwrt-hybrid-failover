package cmd

import (
	"context"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lifecycle"
)

func measureTunnel(ctx context.Context, uri string) (int, error) {
	ob := plan.OutboundPlan{Tag: "country-test", Kind: plan.OutboundVLESS, ProxyURI: uri}
	run := func(iface string) int {
		if iface != "" {
			ob.Kind = plan.OutboundAWG2Bind
			ob.BindIface = iface
			ob.ProxyURI = ""
		}
		reg, e := outbound.NewRegistry(ctx, []plan.OutboundPlan{ob})
		if e != nil {
			return 0
		}
		defer reg.Stop()
		h, e := reg.Handler(ob.Tag)
		if e != nil {
			return 0
		}
		var sum int
		for i := 0; i < 3; i++ {
			c, cancel := context.WithTimeout(ctx, 7*time.Second)
			ms, e := outbound.ProbeHTTP(c, h, "")
			cancel()
			if i == 0 {
				continue
			} // warm up handshakes and DNS
			if e != nil {
				return 0
			}
			sum += ms
		}
		return (sum + 1) / 2
	}
	if strings.HasPrefix(uri, "awg2://") {
		ms, e := lifecycle.ProbeAWG2(uri, run)
		if e != nil {
			return 0, amnezia.APIError("awg_interface")
		}
		return ms, nil
	}
	if !strings.HasPrefix(uri, "vless://") {
		return 0, amnezia.APIError("amnezia_response")
	}
	return run(""), nil
}
