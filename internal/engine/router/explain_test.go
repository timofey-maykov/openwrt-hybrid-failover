package router

import (
	"context"
	"net"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func TestExplainWatch(t *testing.T) {
	p := &plan.Plan{
		Sections:  []plan.SectionPlan{{Name: "test", DirectWhenDown: true}},
		Outbounds: []plan.OutboundPlan{{Tag: plan.DirectTag, Kind: plan.OutboundDirect}, {Tag: "a", Kind: plan.OutboundDirectBind, BindIface: "lo"}, {Tag: "bound", Kind: plan.OutboundFallback, Members: []string{"a"}, TunnelOnly: true}},
		Bindings:  []plan.BindingPlan{{Section: "test", Name: "pin", OnDown: "tunnel"}},
		RuleSets:  []plan.RuleSet{{Tag: "work", Kind: "domains", Domains: []string{"demo.example"}}},
		Routes:    []plan.RouteRule{{Binding: "pin", RuleSetTags: []string{"work"}, OutboundTag: "bound"}, {Reject: true, Domains: []string{"stop.example"}}},
	}
	reg, err := outbound.NewRegistry(context.Background(), p.Outbounds)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	r, err := New(p, reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	x := r.Explain("sub.demo.example", false)
	if x.Section != "test" || x.Channel != "a" || x.Direct || x.Rule != "work" || x.Remaining != 0 {
		t.Fatal(x)
	}
	if v := r.Explain("stop.example", false); !v.Blocked || v.Direct {
		t.Fatal(v)
	}
	if v := r.Explain("notdemo.example", false); v.Channel != plan.DirectTag || !v.Direct {
		t.Fatal(v)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	r.Explain("localhost", true)
	c, err := r.Dial(plan.ConnMeta{Domain: "localhost", Network: "tcp", DstPort: l.Addr().(*net.TCPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if v := r.Explain("localhost", false); v.Observed["tcp direct-out"] != 1 {
		t.Fatal(v)
	}
	r.ExplainFrom("localhost", true, "192.168.1.20")
	for _, ip := range []string{"192.168.1.21", "192.168.1.20"} {
		c, err := r.Dial(plan.ConnMeta{Domain: "localhost", SrcIP: ip, Network: "tcp", DstPort: l.Addr().(*net.TCPAddr).Port})
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	if v := r.ExplainFrom("localhost", false, "192.168.1.20"); v.Observed["tcp direct-out"] != 1 {
		t.Fatal(v)
	}
	if v := r.ExplainFrom("localhost", false, "192.168.1.21"); len(v.Observed) != 0 {
		t.Fatal(v)
	}
	if v := r.Explain("other.example", false); len(v.Observed) != 0 {
		t.Fatal(v)
	}
}

func TestExplainDown(t *testing.T) {
	p := downPlan(true)
	p.Bindings[0].OnDown = "tunnel"
	p.Outbounds[4].TunnelOnly = true
	p.Routes = append(p.Routes, plan.RouteRule{Reject: true, Section: "main", Domains: []string{"reject.example"}})
	ctrl := downControl(p)
	reg, err := outbound.NewRegistry(context.Background(), p.Outbounds)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	if err := reg.StartURLTests(context.Background(), ctrl); err != nil {
		t.Fatal(err)
	}
	r, err := New(p, reg, ctrl)
	if err != nil {
		t.Fatal(err)
	}
	if v := r.Explain("work.example", false); !v.Blocked || v.Direct || v.OnDown != "tunnel" || v.Channel != "" {
		t.Fatal(v)
	}
	if v := r.Explain("reject.example", false); !v.Blocked || v.Direct || v.OnDown != "block" {
		t.Fatal(v)
	}
	if v := r.Explain("youtube.com", false); v.Blocked || !v.Direct || v.Section != "main" || v.Channel != plan.DirectTag {
		t.Fatal(v)
	}
}
