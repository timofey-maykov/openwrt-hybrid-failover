package outbound

import (
	"context"
	"sync"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

// probeIdle gates scheduled URLTest rounds, never forwarding or the first
// round. Only the probe loop creates resume. Traffic and dial errors close it.
type probeIdle struct {
	mu               sync.Mutex
	bytesPerSec      uint64
	timeout          time.Duration
	last, quietSince time.Time
	total            uint64
	resume           chan struct{}
	reported         bool
}

func (g *probeIdle) sample(now time.Time, total uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !now.After(g.last) {
		return false
	}
	elapsed := now.Sub(g.last)
	if g.last.IsZero() || total < g.total ||
		float64(total-g.total) >= float64(g.bytesPerSec)*elapsed.Seconds() {
		g.resetLocked(now)
	}
	g.last, g.total = now, total
	paused := g.resume != nil
	changed := g.reported != paused
	g.reported = paused
	return changed
}

func (g *probeIdle) resetLocked(now time.Time) {
	g.quietSince = now
	if g.resume != nil {
		close(g.resume)
		g.resume = nil
	}
}

func (g *probeIdle) paused() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.resume != nil
}

func (g *probeIdle) wait(ctx context.Context) {
	g.mu.Lock()
	if g.last.IsZero() || g.last.Sub(g.quietSince) < g.timeout {
		g.mu.Unlock()
		return
	}
	ch := make(chan struct{})
	g.resume = ch
	g.mu.Unlock()
	select {
	case <-ctx.Done():
		g.wake()
	case <-ch:
	}
}

func (g *probeIdle) wake() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.resetLocked(time.Now())
}

// WakeURLTest resumes checks after an unsuccessful client dial or a failover.
func (r *Registry) WakeURLTest(section string) {
	if section == "" {
		return
	}
	h, _ := r.Handler(plan.URLTestTag(section))
	if u, ok := h.(*urlTestRunner); ok {
		u.idle.wake()
	}
}

func (r *Registry) SampleURLTestTraffic(now time.Time, totals map[string]uint64) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	changed := false
	for _, u := range r.urltests {
		if total, ok := totals[u.plan.Tag]; ok && u.idle != nil {
			if u.idle.sample(now, total) {
				changed = true
			}
		}
	}
	return changed
}
