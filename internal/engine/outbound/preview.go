package outbound

import (
	"context"
	"net"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

// Preview resolves the same groups as a dial, without a network request or
// changing the hysteresis of a live balance group.
func (r *Registry) Preview(tag, host string) string {
	for depth := 0; depth < 12 && tag != ""; depth++ {
		h, err := r.Handler(tag)
		if err != nil {
			return ""
		}
		if u, ok := h.(*urlTestRunner); ok && u.balance != nil {
			h = u.balance
		}
		switch v := h.(type) {
		case *fallbackHandler:
			tag = v.Active()
		case *balanceHandler:
			copyGroup := &balanceHandler{tiers: make(map[string]int)}
			v.mu.Lock()
			for k, t := range v.tiers {
				copyGroup.tiers[k] = t
			}
			v.mu.Unlock()
			order := copyGroup.rank(siteKey(net.JoinHostPort(host, "443")), v.snapshot())
			if len(order) == 0 {
				return ""
			}
			tag = order[0]
		case *selectorHandler:
			v.mu.RLock()
			tag = v.active
			v.mu.RUnlock()
		case *urlTestRunner:
			tag, _ = v.bestMember()
		case *directHandler:
			return plan.DirectTag
		case *countingHandler:
			if _, failed := v.Handler.(*unavailableHandler); failed {
				return ""
			}
			return tag
		case *unavailableHandler:
			return ""
		default:
			return tag
		}
	}
	return ""
}

type observationKey struct{}

// Observe reports successful leaf dials only. Group selection alone is not
// evidence: a selected member can fail and the next member can succeed.
func Observe(ctx context.Context, fn func(string)) context.Context {
	return context.WithValue(ctx, observationKey{}, fn)
}
func notifyDial(ctx context.Context, tag string) {
	if fn, ok := ctx.Value(observationKey{}).(func(string)); ok {
		fn(tag)
	}
}
