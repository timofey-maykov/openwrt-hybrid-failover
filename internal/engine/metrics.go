package engine

import (
	"log"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/chanmetrics"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

// sampleChannels runs for the life of the process: every chanmetrics.Step it
// reads the channel counters of the running engine and writes the series LuCI
// draws. Between engine restarts it keeps the history in memory.
func (e *Engine) sampleChannels() {
	s := chanmetrics.NewSampler()
	s.Load()
	t := time.NewTicker(chanmetrics.Step)
	defer t.Stop()
	var previous []chanmetrics.Reading
	for now := range t.C {
		readings := e.channelReadings()
		if readings == nil {
			previous = nil
			continue
		}
		// The controller polling interval can exceed the probe interval.
		// Publish transitions on the same tick as the chart, even when the
		// group is not configured to pause while idle.
		if availabilityChanged(previous, readings) {
			if err := WriteRuntimeSnapshot(e.Snapshot()); err == nil {
				previous = readings
			}
		}
		minuteClosed := s.Add(now, readings)
		fine := s.Fine()
		if err := chanmetrics.WriteMonitor(chanmetrics.MonitorFile, fine); err != nil {
			log.Printf("hybrid-failover monitor: %v", err)
		}
		if err := chanmetrics.Write(chanmetrics.FineFile, fine); err != nil {
			log.Printf("hybrid-failover metrics: %v", err)
		}
		if minuteClosed {
			_ = chanmetrics.Write(chanmetrics.CoarseFile, s.Coarse())
		}
	}
}

func availabilityChanged(before, after []chanmetrics.Reading) bool {
	if len(before) != len(after) {
		return true
	}
	for i, a := range after {
		b := before[i]
		if a.Key != b.Key || a.Tag != b.Tag || (a.DelayMs == 0) != (b.DelayMs == 0) || a.Up != b.Up || a.Excluded != b.Excluded {
			return true
		}
	}
	return false
}

func (e *Engine) channelReadings() []chanmetrics.Reading {
	e.mu.RLock()
	rt, ctrl, p := e.rt, e.ctrl, e.plan
	e.mu.RUnlock()
	if rt == nil || p == nil {
		return nil
	}
	chans := channelRuntime(p, rt.Traffic())
	// The controller can poll several minutes apart. Publish pause changes
	// promptly without writing a full engine snapshot on every sample.
	if rt.SampleURLTestTraffic(time.Now(), sectionTraffic(chans)) {
		_ = WriteRuntimeSnapshot(e.Snapshot())
	}
	kinds := make(map[string]plan.OutboundKind, len(p.Outbounds))
	for _, ob := range p.Outbounds {
		kinds[ob.Tag] = ob.Kind
	}
	bound := make(map[string][]string)
	for _, b := range p.Bindings {
		if b.ChannelTag != "" && !b.Missing {
			bound[b.ChannelTag] = append(bound[b.ChannelTag], b.Lists...)
		}
	}
	paused := make(map[string]bool, len(p.Sections))
	for _, sec := range p.Sections {
		paused[sec.Name] = rt.URLTestSelection(sec.Name).Paused
	}
	out := make([]chanmetrics.Reading, 0, len(chans))
	for _, ch := range chans {
		d := ctrl.Delay(ch.Tag)
		delay := 0
		switch {
		case d.OK && d.Delay > 0:
			delay = int(d.Delay.Milliseconds())
			if delay == 0 {
				delay = 1
			}
		case d.Error != "":
			delay = -1
		}
		out = append(out, chanmetrics.Reading{
			Channel: chanmetrics.Channel{
				Key: ch.Section + "/" + ch.ID, Section: ch.Section, ID: ch.ID, Name: ch.Name,
				MetricName: ch.MetricName, Subscription: ch.Subscription, Excluded: ch.Excluded,
				Tag: ch.Tag, Iface: ch.Iface, Kind: channelKind(kinds[ch.Tag]), Lists: bound[ch.Tag],
			},
			CheckedAt: d.CheckedAt, Held: d.Held, Paused: paused[ch.Section],
			RxBytes: ch.Rx, TxBytes: ch.Tx, Conns: ch.Conns, Active: ch.Active,
			DelayMs: delay, Up: delay >= 0,
		})
	}
	return out
}

// sectionTraffic uses the same byte counters as the channel graphs, including
// kernel-spliced connections. Count a shared tunnel just once per section.
func sectionTraffic(chans []ChannelRuntime) map[string]uint64 {
	totals := make(map[string]uint64)
	seen := make(map[[2]string]bool)
	for _, ch := range chans {
		if ch.Iface != "" {
			key := [2]string{ch.Section, ch.Iface}
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		totals[plan.URLTestTag(ch.Section)] += ch.Rx + ch.Tx
	}
	return totals
}

func channelKind(k plan.OutboundKind) string {
	switch k {
	case plan.OutboundAWG2Bind:
		return "awg2"
	case plan.OutboundDirectBind:
		return "vpn"
	case plan.OutboundSelector, plan.OutboundURLTest:
		return "pool"
	default:
		return strings.ToLower(string(k))
	}
}
