package router

import (
	"context"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

type Explanation struct {
	Section   string         `json:"section,omitempty"`
	Rule      string         `json:"rule,omitempty"`
	Binding   string         `json:"binding,omitempty"`
	Channel   string         `json:"channel,omitempty"`
	OnDown    string         `json:"on_down,omitempty"`
	Direct    bool           `json:"direct"`
	Blocked   bool           `json:"blocked"`
	Observed  map[string]int `json:"observed,omitempty"`
	Remaining int            `json:"remaining"`
}
type observation struct {
	domain string
	source string
	until  time.Time
	mu     sync.Mutex
	counts map[string]int
}
type observer struct{ current atomic.Pointer[observation] }

func (r *Router) observe(ctx context.Context, target, network, hint, source string) context.Context {
	o := r.current.Load()
	if o == nil || (o.source != "" && o.source != source) {
		return ctx
	}
	host, _, _ := net.SplitHostPort(target)
	if hint != "" && net.ParseIP(host) != nil {
		host = hint
	}
	if !strings.EqualFold(strings.TrimSuffix(host, "."), o.domain) {
		return ctx
	}
	return outbound.Observe(ctx, func(tag string) {
		if time.Now().Before(o.until) {
			o.mu.Lock()
			o.counts[network+" "+tag]++
			o.mu.Unlock()
		}
	})
}

// Explain runs against the loaded plan, for a new TCP connection. A watch expires even if the browser disappears.
func (r *Router) Explain(domain string, watch bool) Explanation {
	return r.ExplainFrom(domain, watch, "")
}

func (r *Router) ExplainFrom(domain string, watch bool, source string) Explanation {
	var out Explanation
	meta := plan.ConnMeta{Domain: domain, SrcIP: source, Network: "tcp", DstPort: 443}
	rt, err := r.route(meta)
	out.Blocked = err != nil
	out.Section = rt.defaultSection
	out.Direct = rt.section != "" || rt.tag == plan.DirectTag
	if rt.matched != nil {
		rule := rt.matched.rule
		out.Section = rule.Section
		out.Binding = rule.Binding
		out.Direct = r.directSection(rule) != "" || rule.OutboundTag == plan.DirectTag
		if b, ok := r.bindingSection[rule.Binding]; ok {
			out.Section = b.Section
			out.OnDown = b.OnDown
			out.Direct = out.Direct || b.OnDown == "direct"
		}
		for _, key := range rule.RuleSetTags {
			for _, suffix := range r.domainSetsMap[key] {
				if domainMatches(domain, suffix) {
					out.Rule = key
					break
				}
			}
			if out.Rule != "" {
				break
			}
		}
		if rule.OutboundTag == plan.DirectTag {
			out.OnDown = "direct"
		}
	}
	if err != nil {
		out.Direct = false
		if out.OnDown != "tunnel" {
			out.OnDown = "block"
		}
	} else {
		out.Channel = r.registry.Preview(rt.tag, domain)
		out.Direct = out.Direct || out.Channel == plan.DirectTag
		out.Blocked = out.Channel == "" && out.OnDown == "tunnel"
	}
	if watch {
		o := &observation{domain: domain, source: source, until: time.Now().Add(time.Minute), counts: make(map[string]int)}
		r.current.Store(o)
		time.AfterFunc(time.Minute, func() { r.current.CompareAndSwap(o, nil) })
	}
	if o := r.current.Load(); o != nil && o.domain == domain && o.source == source && time.Now().Before(o.until) {
		out.Remaining = int(time.Until(o.until).Seconds()) + 1
		out.Observed = make(map[string]int)
		o.mu.Lock()
		for k, v := range o.counts {
			out.Observed[k] = v
		}
		o.mu.Unlock()
	}
	return out
}
