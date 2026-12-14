package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/control"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func TestFailedDialResumesIdleSection(t *testing.T) {
	checked := make(chan struct{}, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case checked <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	tag := plan.URLTestTag("main")
	p := &plan.Plan{
		DNS:      plan.DNSPlan{FakeIPRange: plan.FakeIPRange},
		Sections: []plan.SectionPlan{{Name: "main", ConnectionType: "proxy", SelectorTag: "main-out"}},
		Outbounds: []plan.OutboundPlan{
			{Tag: "local", Kind: plan.OutboundDirect},
			{Tag: tag, Kind: plan.OutboundURLTest, Members: []string{"local"},
				URLTest: &plan.URLTestPlan{URL: server.URL, Interval: "1s", Idle: "1s", IdleThresholdKBps: 10}},
			{Tag: "main-out", Kind: plan.OutboundSelector, Members: []string{tag}},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reg, err := outbound.NewRegistry(ctx, p.Outbounds)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	r, err := New(p, reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{time.Now().Add(-3 * time.Second), time.Now()} {
		reg.SampleURLTestTraffic(at, map[string]uint64{tag: 0})
	}
	if err := reg.StartURLTests(ctx, control.New()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for !reg.URLTestSelection(tag).Paused {
		if time.Now().After(deadline) {
			t.Fatal("checks did not pause")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-checked:
	default:
		t.Fatal("no initial check")
	}
	// Invalid port guarantees a dial error without relying on a free port.
	if c, err := r.Dial(plan.ConnMeta{Network: "tcp", DstIP: "127.0.0.1", DstPort: 65536}); err == nil {
		c.Close()
		t.Fatal("unexpected successful dial")
	}
	select {
	case <-checked:
	case <-time.After(2 * time.Second):
		t.Fatal("failed dial did not trigger a fresh check")
	}
}
