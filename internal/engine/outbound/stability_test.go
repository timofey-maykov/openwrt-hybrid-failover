package outbound

import (
	"strings"
	"testing"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/control"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func TestStabilityAndRecovery(t *testing.T) {
	u := newURLTestRunner(plan.OutboundPlan{Members: []string{"a", "b"}}, nil)
	now := time.Now()
	for i, step := range []struct {
		a, b         int
		want, reason string
	}{
		{10, 200, "a", ""}, {-1, 200, "b", "urltest unavailable"},
		{10, 200, "a", "urltest faster"}, {10, 200, "a", "urltest faster"},
		{-1, 200, "b", "urltest unavailable"}, {10, 200, "b", "urltest unavailable"},
		{10, -1, "a", "urltest unavailable"},  // no stable option
		{10, 200, "a", "urltest unavailable"}, // recovered
		{-1, -1, "a", "urltest unavailable"}, {-1, -1, "a", "urltest unavailable"},
		{10, 200, "a", "urltest unavailable"}, {10, 200, "a", "urltest unavailable"},
		{10, 200, "a", "urltest unavailable"},
	} {
		u.updateSelection(map[string]int{"a": step.a, "b": step.b}, now.Add(time.Duration(i)*time.Second))
		if u.active != step.want || u.reason != step.reason {
			t.Fatalf("step %d: %s %s", i, u.active, u.reason)
		}
	}
}

func TestUnstableSelectionLastResort(t *testing.T) {
	u := newURLTestRunner(plan.OutboundPlan{Members: []string{"a", "b"}}, nil)
	for _, a := range []int{10, -1, -1, 10} {
		u.updateSelection(map[string]int{"a": a, "b": -1}, time.Now())
	}
	u.updateSelection(map[string]int{"a": 10, "b": 200}, time.Now())
	if u.active != "a" {
		t.Fatal("both members on probation")
	}
	// A first successful measurement of a previously untested spare.
	u = newURLTestRunner(plan.OutboundPlan{Members: []string{"a", "b"}}, nil)
	for _, a := range []int{10, -1, -1, 10} {
		u.updateSelection(map[string]int{"a": a}, time.Now())
	}
	u.updateSelection(map[string]int{"a": 10, "b": 200}, time.Now())
	if u.active != "b" || u.reason != "urltest unstable" {
		t.Fatal(u.active, u.reason)
	}
}

func TestTunnelFallbackOnly(t *testing.T) {
	ctrl := control.New()
	r := &Registry{ctrl: ctrl}
	f := fallbackHandler{registry: r, preferred: "a", members: []string{"a", "b", "c", plan.DirectTag}, tunnelOnly: true}
	ctrl.SetDelay("a", plan.DelaySample{OK: true, Delay: 300})
	ctrl.SetDelay("b", plan.DelaySample{OK: true, Delay: 10, Unstable: true})
	ctrl.SetDelay("c", plan.DelaySample{OK: true, Delay: 100})
	if got := strings.Join(f.order(), ""); got != "acb" {
		t.Fatal(got)
	}
	for _, m := range []string{"a", "c", "b"} {
		if f.Active() != m {
			t.Fatal(f.Active(), m)
		}
		ctrl.SetDelay(m, plan.DelaySample{Error: "timeout"})
	}
	if f.Active() != "" {
		t.Fatal(f.Active())
	}
	b := balanceHandler{}
	if got := strings.Join(b.rank("test", []balanceMember{{tag: "a", down: true}, {tag: "b", unstable: true}, {tag: "c", delay: 100}}), ""); got != "cba" {
		t.Fatal(got)
	}
}

func TestFiveRoundWindowAndThreeSuccesses(t *testing.T) {
	var history uint8
	for i, ok := range []bool{false, true, true, true, false, true, true, true} {
		history = nextProbeHistory(history, ok)
		if (history&onProbation != 0) != (i >= 4 && i < 7) {
			t.Fatal(i, history)
		}
	}
}
