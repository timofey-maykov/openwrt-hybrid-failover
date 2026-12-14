package router

import (
	"context"
	"fmt"
	"net"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/listroutes"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestTunnelOnlyAcrossSubscriptionChanges(t *testing.T) {
	const link = "socks5://127.0.0.1:1"
	for _, links := range []string{"", " list urltest_proxy_links 'socks5://127.0.0.1:2'", " list urltest_proxy_links '" + link + "'"} {
		pkg, err := uci.Parse(fmt.Sprintf(`config section 'main'
 option connection_type 'proxy'
 option proxy_config_type 'urltest'
 option direct_when_down '1'
 list udp_routed_ips '192.0.2.1'
%s
config user_list 'work'
 option section 'main'
 option domains_text 'work.example'
config list_route 'pinned'
 option section 'main'
 list lists 'user:work'
 option channel '%s'
 option on_down 'tunnel'
`, links, channels.ID(link)))
		if err != nil || len(listroutes.Validate(pkg)) != 0 {
			t.Fatal(err, listroutes.Validate(pkg))
		}
		p, err := plan.CompilePlan(pkg)
		if err != nil {
			t.Fatal(err)
		}
		ctrl := downControl(p)
		reg, err := outbound.NewRegistry(context.Background(), p.Outbounds)
		if err != nil {
			t.Fatal(err)
		}
		defer reg.Stop()
		r, err := New(p, reg, ctrl)
		if err != nil {
			t.Fatal(err)
		}
		ip, ok := r.ResolveFakeIP("sub.work.example")
		if !ok {
			t.Fatal("no fakeip")
		}
		for _, network := range []string{"tcp", "udp"} {
			meta := plan.ConnMeta{SrcIP: "192.0.2.1", DstIP: ip, DstPort: 443, Network: network}
			if network == "tcp" {
				meta.Domain = "other.example"
			}
			rt, err := r.route(meta)
			if links == "" {
				if err == nil {
					t.Fatal("empty section must reject", rt)
				}
				continue
			}
			if err != nil || rt.section != "" || rt.tag != plan.BindingTag("main", "pinned") {
				t.Fatal(rt, err)
			}
			if members := p.Outbounds[len(p.Outbounds)-1].Members; len(members) != 1 || members[0] != "main-1-out" {
				t.Fatal(members)
			}
		}
		if tag, err := r.Route(plan.ConnMeta{Domain: "other.example", Network: "tcp"}); err != nil || tag != plan.DirectTag {
			t.Fatal(tag, err)
		}
	}
}

func TestTunnelDialFailureCannotRetryDirect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	p := downPlan(true)
	p.Bindings[0].OnDown = "tunnel"
	p.Routes[0].IPCIDR = []string{"127.0.0.1/32"}
	p.Outbounds[2] = plan.OutboundPlan{Tag: "main-2-out", Kind: plan.OutboundSocks, ProxyURI: "socks5://127.0.0.1:1"}
	p.Outbounds[4].TunnelOnly = true
	reg, err := outbound.NewRegistry(context.Background(), p.Outbounds)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	r, err := New(p, reg, downControl(p, "main-2-out"))
	if err != nil {
		t.Fatal(err)
	}
	meta := plan.ConnMeta{DstIP: "127.0.0.1", DstPort: ln.Addr().(*net.TCPAddr).Port, Network: "tcp"}
	if c, err := r.Dial(meta); err == nil {
		c.Close()
		t.Fatal("TCP went direct")
	}
	meta.Network = "udp"
	if c, err := r.DialUDP(context.Background(), meta); err == nil {
		c.Close()
		t.Fatal("UDP went direct")
	}
}
