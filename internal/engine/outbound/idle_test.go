package outbound

import (
	"context"
	"testing"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/control"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func awaitPause(t *testing.T, g *probeIdle) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !g.paused() {
		if time.Now().After(deadline) {
			t.Fatal("scheduled checks did not pause")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestIdleThreshold(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &probeIdle{bytesPerSec: 10000, timeout: 5 * time.Second}
	start := time.Now().Add(-time.Minute)
	g.sample(start, 500)
	g.sample(start.Add(2*time.Second), 20499) // below by one byte
	g.sample(start.Add(3*time.Second), 30499) // exactly at threshold
	g.sample(start.Add(7*time.Second), 30500)
	if g.last.Sub(g.quietSince) != 4*time.Second {
		t.Fatal("did not restart quiet period")
	}
	g.sample(start.Add(8*time.Second), 31000)
	done := make(chan struct{})
	go func() { defer close(done); g.wait(ctx) }()
	awaitPause(t, g)
	if !g.sample(start.Add(10*time.Second), 50999) || !g.paused() {
		t.Fatal("noise woke group")
	}
	if !g.sample(start.Add(12*time.Second), 70999) || g.paused() {
		t.Fatal("threshold did not wake group")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("probe loop stayed asleep")
	}
	g.sample(start.Add(16*time.Second), 4)
	if !g.last.Equal(g.quietSince) {
		t.Fatal("reset counter treated as quiet traffic")
	}
}

func TestPausedProbeLoop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tag := plan.URLTestTag("main")
	p := plan.OutboundPlan{Tag: tag, Kind: plan.OutboundURLTest, Members: []string{"fake"},
		URLTest: &plan.URLTestPlan{IdleThresholdKBps: 10, Idle: "1s", Interval: "1s", URL: "http://example.test/", LogLevel: plan.URLTestLogOff}}
	reg, err := NewRegistry(ctx, []plan.OutboundPlan{p})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	h := newCountingHandler(&fakeProbeHandler{response: "HTTP/1.1 204 No Content\r\n\r\n"}, plan.OutboundSocks)
	reg.handlers["fake"] = h
	u := reg.urltests[0]
	start := time.Now().Add(-10 * time.Second)
	sample := func(s int, total uint64) {
		reg.SampleURLTestTraffic(start.Add(time.Duration(s)*time.Second), map[string]uint64{tag: total})
	}
	sample(0, 0)
	sample(2, 100)
	ctrl := control.New()
	if err := reg.StartURLTests(ctx, ctrl); err != nil {
		t.Fatal(err)
	}
	awaitPause(t, u.idle)
	if !ctrl.Delay("fake").OK || !reg.URLTestSelection(tag).Paused || h.ctr.stat().Conns != 0 {
		t.Fatal("initial probe skipped, missing status or probe counted as traffic")
	}
	reg.WakeURLTest("other")
	if !u.idle.paused() {
		t.Fatal("other section woke the group")
	}
	reg.WakeURLTest("main")
	if u.idle.paused() {
		t.Fatal("failed connection did not wake group")
	}
	u.Stop()
}

func TestIdleDisabledAndCancel(t *testing.T) {
	p := plan.OutboundPlan{URLTest: &plan.URLTestPlan{Idle: "5m"}}
	if newURLTestRunner(p, nil).idle != nil {
		t.Fatal("existing installation opted in")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &probeIdle{timeout: time.Second, bytesPerSec: 1000}
	g.sample(time.Now().Add(-time.Minute), 0)
	g.sample(time.Now(), 0)
	done := make(chan struct{})
	go func() { defer close(done); g.wait(ctx) }()
	awaitPause(t, g)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancel did not release wait")
	}
	if g.paused() {
		t.Fatal("still paused after shutdown")
	}
}

func TestConsecutiveProbeFailures(t *testing.T) {
	ctx := context.Background()
	p := plan.OutboundPlan{Tag: plan.URLTestTag("main"), Kind: plan.OutboundURLTest, Members: []string{"fake"},
		URLTest: &plan.URLTestPlan{FailureThreshold: 2, URL: "http://example.test/", LogLevel: plan.URLTestLogOff}}
	reg, err := NewRegistry(ctx, []plan.OutboundPlan{p})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	ctrl := control.New()
	for i, tc := range []struct{ success, available bool }{
		{false, false}, {true, true}, {false, true}, {true, true}, {false, true}, {false, false}, {true, true},
	} {
		response := "HTTP/1.1 503 Unavailable\r\n\r\n"
		if tc.success {
			response = "HTTP/1.1 204 No Content\r\n\r\n"
		}
		h := newCountingHandler(&fakeProbeHandler{response: response}, plan.OutboundSocks)
		reg.handlers["fake"] = h
		if reg.urltests[0].probe(ctx, ctrl) != tc.available || ctrl.Delay("fake").OK != tc.available || h.ctr.stat().Conns != 0 {
			t.Fatalf("round %d, delay %+v", i, ctrl.Delay("fake"))
		}
	}
}

func TestProbeOnlyNeverSelected(t *testing.T) {
	ctx := context.Background()
	p := plan.OutboundPlan{Tag: plan.URLTestTag("main"), Kind: plan.OutboundURLTest, Members: []string{"member"},
		URLTest: &plan.URLTestPlan{URL: "http://example.test/", ProbeOnly: []string{"excluded"}, LogLevel: plan.URLTestLogOff}}
	reg, err := NewRegistry(ctx, []plan.OutboundPlan{p})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Stop()
	ctrl := control.New()
	reg.handlers["member"] = &fakeProbeHandler{response: "HTTP/1.1 503 Unavailable\r\n\r\n"}
	reg.handlers["excluded"] = &fakeProbeHandler{response: "HTTP/1.1 204 No Content\r\n\r\n"}
	if reg.urltests[0].probe(ctx, ctrl) || !ctrl.Delay("excluded").OK || ctrl.Delay("member").OK {
		t.Fatal("excluded success masked outage or was not measured")
	}
	if got := reg.URLTestActive(p.Tag); got != "member" {
		t.Fatal(got)
	}
}
