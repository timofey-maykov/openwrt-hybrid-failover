package outbound

import (
	"context"
	"fmt"
	"log"
	"math/bits"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/delayhistory"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/control"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/secrets"
)

type Handler interface {
	Tag() string
	DialTCP(ctx context.Context, network, address string) (net.Conn, error)
	DialUDP(ctx context.Context, network, address string) (net.PacketConn, error)
	Close() error
}

type Registry struct {
	mu        sync.RWMutex
	handlers  map[string]Handler
	selectors map[string]*selectorHandler
	urltests  []*urlTestRunner
	counters  map[string]*countingHandler
	groups    map[string]*fallbackHandler
	ctrl      *control.Control
	failed    map[string]error
}

// NewRegistry builds outbound handlers. ctx bounds the lifetime of any
// background work a handler starts internally (e.g. a hysteria2/QUIC
// client's own connection goroutines): without a real, cancellable context
// here those handlers use context.Background() and never observe the
// engine stopping, so a slow/stuck first dial leaks their connection and
// goroutines indefinitely across every engine restart.
func NewRegistry(ctx context.Context, plans []plan.OutboundPlan) (*Registry, error) {
	r := &Registry{
		handlers:  make(map[string]Handler),
		selectors: make(map[string]*selectorHandler),
		counters:  make(map[string]*countingHandler),
		groups:    make(map[string]*fallbackHandler),
		failed:    make(map[string]error),
	}
	for _, p := range plans {
		h, err := newHandler(ctx, p)
		if err != nil {
			switch p.Kind {
			case plan.OutboundVLESS, plan.OutboundTrojan, plan.OutboundShadowsocks, plan.OutboundSocks, plan.OutboundHysteria2:
				// A broken server stays visible and fails closed. Other servers,
				// DNS and routing must survive its initialization failure.
				err = fmt.Errorf("outbound %q unavailable: %s", p.Tag, secrets.MaskSecrets(err.Error()))
				r.failed[p.Tag] = err
				h = &unavailableHandler{tag: p.Tag, err: err}
				log.Printf("hybrid-failover: %v", err)
			default:
				r.Stop()
				return nil, fmt.Errorf("outbound %q: %w", p.Tag, err)
			}
		}
		switch p.Kind {
		case plan.OutboundSelector:
			sh := &selectorHandler{
				tag:      p.Tag,
				members:  p.Members,
				active:   p.Default,
				registry: r,
			}
			if sh.active == "" && len(p.Members) > 0 {
				sh.active = p.Members[0]
			}
			r.handlers[p.Tag] = sh
			r.selectors[p.Tag] = sh
		case plan.OutboundURLTest:
			ut := newURLTestRunner(p, r)
			r.handlers[p.Tag] = ut
			r.urltests = append(r.urltests, ut)
		case plan.OutboundFallback:
			fh := &fallbackHandler{tag: p.Tag, members: p.Members, registry: r, tunnelOnly: p.TunnelOnly, preferred: p.Default}
			r.handlers[p.Tag] = fh
			r.groups[p.Tag] = fh
		case plan.OutboundBalance:
			r.handlers[p.Tag] = &balanceHandler{tag: p.Tag, members: p.Members, registry: r}
		case plan.OutboundDirect:
			r.handlers[p.Tag] = h
		default:
			ch := newCountingHandler(h, p.Kind)
			r.handlers[p.Tag] = ch
			r.counters[p.Tag] = ch
		}
	}
	return r, nil
}

func newHandler(ctx context.Context, p plan.OutboundPlan) (Handler, error) {
	switch p.Kind {
	case plan.OutboundDirect:
		return &directHandler{tag: p.Tag, direct: true}, nil
	case plan.OutboundDirectBind, plan.OutboundAWG2Bind:
		return &directHandler{tag: p.Tag, bindIface: p.BindIface}, nil
	case plan.OutboundHysteria2:
		return newHysteria2Handler(ctx, p)
	case plan.OutboundVLESS:
		return newVLESSHandler(p)
	case plan.OutboundTrojan, plan.OutboundShadowsocks, plan.OutboundSocks:
		return newProxyHandler(p)
	case plan.OutboundURLTest, plan.OutboundSelector, plan.OutboundFallback, plan.OutboundBalance:
		return &directHandler{tag: p.Tag}, nil
	default:
		return nil, fmt.Errorf("unsupported kind %q", p.Kind)
	}
}

// ReplaceVLESS publishes a complete batch under the same lock as Handler.
// VLESS owns no shared session. Existing streams keep their old connection
// and counter; subsequent dials pick up the new server port.
func (r *Registry) ReplaceVLESS(changes []plan.OutboundPlan) bool {
	replacements := make(map[string]Handler, len(changes))
	for _, ob := range changes {
		if ob.Kind != plan.OutboundVLESS {
			return false
		}
		h, err := newVLESSHandler(ob)
		if err != nil {
			return false
		}
		replacements[ob.Tag] = h
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for tag := range replacements {
		old := r.counters[tag]
		if old == nil {
			return false
		}
		if _, ok := old.Handler.(*vlessHandler); !ok {
			return false
		}
	}
	for tag, h := range replacements {
		next := newCountingHandler(h, plan.OutboundVLESS)
		next.ctr = r.counters[tag].ctr
		r.handlers[tag], r.counters[tag] = next, next
	}
	return true
}

func (r *Registry) Handler(tag string) (Handler, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[tag]
	if !ok {
		return nil, fmt.Errorf("outbound %q not found", tag)
	}
	return h, nil
}

func (r *Registry) DialTCP(ctx context.Context, tag, network, address string) (net.Conn, error) {
	h, err := r.Handler(tag)
	if err != nil {
		return nil, err
	}
	return h.DialTCP(ctx, network, address)
}

func (r *Registry) DialUDP(ctx context.Context, tag, network, address string) (net.PacketConn, error) {
	h, err := r.Handler(tag)
	if err != nil {
		return nil, err
	}
	return h.DialUDP(ctx, network, address)
}

func (r *Registry) SelectorActive(section string) (string, error) {
	selectorTag := plan.OutboundTag(section)
	r.mu.RLock()
	sh, ok := r.selectors[selectorTag]
	r.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("selector for section %q not found", section)
	}
	sh.mu.RLock()
	active := sh.active
	sh.mu.RUnlock()
	if active == "" {
		return "", fmt.Errorf("selector %q has no active member", selectorTag)
	}
	return active, nil
}

func (r *Registry) SetSelector(section, tag string) error {
	selectorTag := plan.OutboundTag(section)
	r.mu.RLock()
	sh, ok := r.selectors[selectorTag]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("selector for section %q not found", section)
	}
	changed, err := sh.setActive(tag)
	if err != nil {
		return err
	}
	if changed {
		r.WakeURLTest(section)
	}
	return nil
}

func (r *Registry) StartURLTests(ctx context.Context, ctrl *control.Control) error {
	r.mu.Lock()
	r.ctrl = ctrl
	r.mu.Unlock()
	for tag, err := range r.failed {
		ctrl.SetDelay(tag, plan.DelaySample{Tag: tag, OK: false, Error: err.Error()})
	}
	for _, ut := range r.urltests {
		if err := ut.Start(ctx, ctrl); err != nil {
			return err
		}
	}
	return nil
}

func (r *Registry) Stop() {
	for _, ut := range r.urltests {
		ut.Stop()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, h := range r.handlers {
		_ = h.Close()
	}
	r.handlers = nil
	r.selectors = nil
	r.counters = nil
	r.groups = nil
	r.urltests = nil
}

func (r *Registry) control() *control.Control {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ctrl
}

// Traffic returns the connection and byte counters of every leaf outbound.
func (r *Registry) Traffic() map[string]TrafficStat {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]TrafficStat, len(r.counters))
	for tag, ch := range r.counters {
		out[tag] = ch.ctr.stat()
	}
	return out
}

// FallbackActive returns the member a fallback group (a list bound to one
// channel) dials now, empty for an unknown tag.
func (r *Registry) FallbackActive(tag string) string {
	r.mu.RLock()
	fh, ok := r.groups[tag]
	r.mu.RUnlock()
	if !ok {
		return ""
	}
	return fh.Active()
}

// URLTestSelection is sampled under one lock. The initial candidate is
// provisional until the first probe round has finished.
type URLTestSelection struct {
	Paused     bool
	Member     string
	Since      time.Time
	LastSwitch time.Time
	Previous   string
	Reason     string
}

func (r *Registry) URLTestSelection(tag string) URLTestSelection {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, ut := range r.urltests {
		if ut.plan.Tag != tag {
			continue
		}
		ut.mu.RLock()
		defer ut.mu.RUnlock()
		member, err := ut.bestMemberLocked()
		if err != nil {
			return URLTestSelection{}
		}
		return URLTestSelection{Member: member, Paused: ut.idle.paused(), Since: ut.since, LastSwitch: ut.lastSwitch, Previous: ut.previous, Reason: ut.reason}
	}
	return URLTestSelection{}
}

func (r *Registry) URLTestActive(tag string) string {
	return r.URLTestSelection(tag).Member
}

type directHandler struct {
	direct    bool
	tag       string
	bindIface string
}

func (d *directHandler) Tag() string { return d.tag }

func (d *directHandler) DialTCP(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := outboundDialer(d.bindIface).DialContext(ctx, network, address)
	if err == nil && d.direct {
		notifyDial(ctx, plan.DirectTag)
	}
	return c, err
}

func (d *directHandler) DialUDP(ctx context.Context, network, address string) (net.PacketConn, error) {
	c, err := outboundDialer(d.bindIface).DialContext(ctx, "udp", address)
	if err != nil {
		return nil, err
	}
	if d.direct {
		notifyDial(ctx, plan.DirectTag)
	}
	return &connectedPacketConn{Conn: c}, nil
}

func (d *directHandler) Close() error { return nil }

type selectorHandler struct {
	mu       sync.RWMutex
	tag      string
	members  []string
	active   string
	registry *Registry
}

func (s *selectorHandler) Tag() string { return s.tag }

func (s *selectorHandler) setActive(tag string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.members {
		if m == tag {
			changed := s.active != tag
			s.active = tag
			return changed, nil
		}
	}
	return false, fmt.Errorf("tag %q not in selector %q", tag, s.tag)
}

func (s *selectorHandler) activeHandler() (Handler, error) {
	s.mu.RLock()
	active := s.active
	s.mu.RUnlock()
	if active == "" {
		return nil, fmt.Errorf("selector %q has no active member", s.tag)
	}
	return s.registry.Handler(active)
}

func (s *selectorHandler) DialTCP(ctx context.Context, network, address string) (net.Conn, error) {
	h, err := s.activeHandler()
	if err != nil {
		return nil, err
	}
	return h.DialTCP(ctx, network, address)
}

func (s *selectorHandler) DialUDP(ctx context.Context, network, address string) (net.PacketConn, error) {
	h, err := s.activeHandler()
	if err != nil {
		return nil, err
	}
	return h.DialUDP(ctx, network, address)
}

func (s *selectorHandler) Close() error { return nil }

type urlTestRunner struct {
	idle *probeIdle
	// Only the probe loop accesses down. Each group tracks its own outages.
	down              map[string]bool
	probeLog          *log.Logger
	plan              plan.OutboundPlan
	registry          *Registry
	cancel            context.CancelFunc
	done              chan struct{}
	mu                sync.RWMutex
	active            string
	since, lastSwitch time.Time
	previous          string
	reason            string
	recent            map[string]uint8
	misses            map[string]int
	balance           *balanceHandler
}

func newURLTestRunner(p plan.OutboundPlan, r *Registry) *urlTestRunner {
	u := &urlTestRunner{plan: p, registry: r, recent: make(map[string]uint8), misses: make(map[string]int)}
	if p.URLTest != nil && p.URLTest.Balance {
		u.balance = &balanceHandler{tag: p.Tag, members: p.Members, registry: r}
	}
	if cfg := p.URLTest; cfg != nil && cfg.IdleThresholdKBps > 0 {
		u.idle = &probeIdle{bytesPerSec: uint64(cfg.IdleThresholdKBps) * 1000, timeout: parseDuration(cfg.Idle, 5*time.Minute)}
	}
	// OpenWrt procd maps stdout to daemon.info and stderr to daemon.err.
	// Keep all other engine logs on their usual stream.
	if p.URLTest != nil && p.URLTest.LogLevel != plan.URLTestLogOff {
		out := os.Stdout
		if p.URLTest.LogLevel == plan.URLTestLogError {
			out = os.Stderr
		}
		u.probeLog = log.New(out, "hybrid-failover urltest ", 0)
		u.down = make(map[string]bool)
	}
	if len(p.Members) > 0 {
		u.active = p.Members[0]
	}
	return u
}

func (u *urlTestRunner) Tag() string { return u.plan.Tag }

func (u *urlTestRunner) DialTCP(ctx context.Context, network, address string) (net.Conn, error) {
	if u.balance != nil {
		return u.balance.DialTCP(ctx, network, address)
	}
	best, err := u.bestMember()
	if err != nil {
		return nil, err
	}
	return u.registry.DialTCP(ctx, best, network, address)
}

func (u *urlTestRunner) DialUDP(ctx context.Context, network, address string) (net.PacketConn, error) {
	if u.balance != nil {
		return u.balance.DialUDP(ctx, network, address)
	}
	best, err := u.bestMember()
	if err != nil {
		return nil, err
	}
	h, err := u.registry.Handler(best)
	if err != nil {
		return nil, err
	}
	return h.DialUDP(ctx, network, address)
}

func (u *urlTestRunner) Close() error { return nil }

func (u *urlTestRunner) bestMember() (string, error) {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.bestMemberLocked()
}

func (u *urlTestRunner) bestMemberLocked() (string, error) {
	if len(u.plan.Members) == 0 {
		return "", fmt.Errorf("urltest %q has no members", u.plan.Tag)
	}
	active := u.active
	if active != "" && u.registry.failed[active] == nil {
		return active, nil
	}
	for _, member := range u.plan.Members {
		if u.registry.failed[member] == nil {
			return member, nil
		}
	}
	return "", fmt.Errorf("urltest %q has no usable members", u.plan.Tag)
}

type unavailableHandler struct {
	tag string
	err error
}

func (h *unavailableHandler) Tag() string  { return h.tag }
func (h *unavailableHandler) Close() error { return nil }
func (h *unavailableHandler) DialTCP(context.Context, string, string) (net.Conn, error) {
	return nil, h.err
}
func (h *unavailableHandler) DialUDP(context.Context, string, string) (net.PacketConn, error) {
	return nil, h.err
}

func (u *urlTestRunner) Start(ctx context.Context, ctrl *control.Control) error {
	if u.plan.URLTest == nil {
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	u.cancel = cancel
	u.done = make(chan struct{})
	go func() { defer close(u.done); u.loop(runCtx, ctrl) }()
	return nil
}

// Stop cancels the probe loop and waits for it to exit. Bounded: the ctx
// passed to NewRegistry should make any in-flight dial abort promptly on
// cancel, but this timeout is a backstop against an unexpected hang leaving
// Registry.Stop (and its caller) blocked forever.
func (u *urlTestRunner) Stop() {
	if u.cancel == nil {
		return
	}
	u.cancel()
	select {
	case <-u.done:
	case <-time.After(10 * time.Second):
	}
}

// While no member answers, probe again soon instead of waiting a whole
// interval: the first round at boot runs before the uplink is up (PPPoE can
// take over a minute), and with a 10 minute interval the channels would show
// as down for ten minutes after every start.
const (
	probeRetryFirst = 5 * time.Second
	probeRetryMax   = time.Minute
)

// nextProbeWait is the time to the next round. failedRounds counts the rounds
// in a row in which no member answered; elapsed is how long the last round
// took, so that a healthy schedule keeps its period.
func nextProbeWait(interval time.Duration, failedRounds int, elapsed time.Duration) time.Duration {
	if failedRounds <= 0 {
		if w := interval - elapsed; w > time.Second {
			return w
		}
		return time.Second
	}
	w := probeRetryMax
	if failedRounds <= 4 {
		w = probeRetryFirst << (failedRounds - 1)
	}
	if w > probeRetryMax {
		w = probeRetryMax
	}
	if w > interval {
		w = interval
	}
	return w
}

func (u *urlTestRunner) loop(ctx context.Context, ctrl *control.Control) {
	interval := parseDuration(u.plan.URLTest.Interval, 30*time.Second)
	failed := 0
	for {
		if ctx.Err() != nil {
			return
		}
		started := time.Now()
		if u.probe(ctx, ctrl) {
			failed = 0
		} else {
			failed++
		}
		timer := time.NewTimer(nextProbeWait(interval, failed, time.Since(started)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		// Never suspend recovery while every candidate is down.
		if failed == 0 && u.idle != nil {
			u.idle.wait(ctx)
		}
	}
}

// logProbe records one failure per outage, even if the error changes on
// every attempt. The controller and delay history still get every sample.
func (u *urlTestRunner) logProbe(member string, err error) {
	if u.probeLog == nil || u.down[member] == (err != nil) {
		return
	}
	if err != nil {
		u.down[member] = true
		u.probeLog.Printf("%s: %s", member, secrets.MaskSecrets(err.Error()))
		return
	}
	delete(u.down, member)
	if u.plan.URLTest.LogLevel != plan.URLTestLogError {
		u.probeLog.Printf("%s: recovered", member)
	}
}

// probe runs one round and reports whether at least one member answered.
func (u *urlTestRunner) probe(parent context.Context, ctrl *control.Control) bool {
	if u.plan.URLTest == nil || len(u.plan.Members)+len(u.plan.URLTest.ProbeOnly) == 0 {
		return true
	}
	testURL := u.plan.URLTest.URL
	delays := make(map[string]int, len(u.plan.Members))
	batch := make(map[string]delayhistory.SampleInput, len(u.plan.Members))
	// Never mutate the shared member slice. Only selectable results feed
	// the picker, probation and retry timer.
	targets := u.plan.Members
	if len(u.plan.URLTest.ProbeOnly) > 0 {
		targets = slices.Concat(targets, u.plan.URLTest.ProbeOnly)
	}
	for _, member := range targets {
		if parent.Err() != nil {
			return true
		}
		h, err := u.registry.Handler(member)
		var ms int
		if err == nil {
			// Do not let the group's own HTTP probes keep it awake.
			if counted, ok := h.(*countingHandler); ok {
				h = counted.Handler
			}
			ms, err = probeMemberWithRetry(parent, h, testURL)
		}
		if parent.Err() != nil {
			return true
		}
		if err != nil {
			// Keep the raw failure in history. Only a previously working
			// channel can coast through a short outage.
			batch[member] = delayhistory.SampleInput{OK: false, Error: err.Error()}
			prev := ctrl.Delay(member)
			if ms := u.holdDelay(member, prev); ms > 0 {
				prev.Held = true
				prev.CheckedAt = time.Now().Unix()
				ctrl.SetDelay(member, prev)
				delays[member] = ms
				batch[member] = delayhistory.SampleInput{Held: true, Error: err.Error()}
				continue
			}
			u.logProbe(member, err)
			ctrl.SetDelay(member, plan.DelaySample{Tag: member, CheckedAt: time.Now().Unix(), OK: false, Error: err.Error()})
			delays[member] = -1
			continue
		}
		delete(u.misses, member)
		u.logProbe(member, nil)
		// Publish successful measurements immediately, even when slower
		// peers are still being checked. Only the probe loop advances history.
		ctrl.SetDelay(member, plan.DelaySample{Tag: member, CheckedAt: time.Now().Unix(), OK: true, Delay: time.Duration(ms) * time.Millisecond, Unstable: nextProbeHistory(u.recent[member], true)&onProbation != 0})
		delays[member] = ms
		batch[member] = delayhistory.SampleInput{DelayMs: ms, OK: true}
	}
	_ = delayhistory.RecordBatch(batch)
	for _, member := range u.plan.URLTest.ProbeOnly {
		delete(delays, member)
	}
	if len(u.plan.Members) == 0 {
		return true
	}
	u.updateSelection(delays, time.Now().UTC())
	for _, ms := range delays {
		if ms > 0 {
			return true
		}
	}
	return false
}

func (u *urlTestRunner) holdDelay(tag string, prev plan.DelaySample) int {
	if !prev.OK || prev.Delay <= 0 || u.plan.URLTest.FailureThreshold < 2 {
		return 0
	}
	if u.misses == nil {
		u.misses = make(map[string]int)
	}
	u.misses[tag]++
	if u.misses[tag] >= u.plan.URLTest.FailureThreshold {
		return 0
	}
	return max(1, int(prev.Delay.Milliseconds()))
}

// Each bit records one failed round. Two misses in five rounds put a
// member on probation until three consecutive successes. Keep probing it
// and allow it as a last resort if every healthy candidate is on probation.
func (u *urlTestRunner) updateSelection(delays map[string]int, now time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	stable := make(map[string]int, len(delays))
	for tag, ms := range delays {
		u.recent[tag] = nextProbeHistory(u.recent[tag], ms > 0)
		if ms > 0 && u.recent[tag]&onProbation == 0 {
			stable[tag] = ms
		}
	}
	eligible := stable
	if len(eligible) == 0 {
		eligible = delays
	}
	next := pickURLTestMember(u.plan, eligible, u.active)
	if u.since.IsZero() {
		// The first usable result starts the timer, not the switch history.
		if delays[next] > 0 {
			u.since = now
		}
	} else if next != u.active {
		switch {
		case delays[u.active] <= 0:
			u.reason = "urltest unavailable"
		case u.recent[u.active]&onProbation != 0 && len(stable) > 0:
			u.reason = "urltest unstable"
		default:
			u.reason = "urltest faster"
		}
		u.previous = u.active
		u.since, u.lastSwitch = now, now
	}
	u.active = next
}

const onProbation uint8 = 1 << 5

func nextProbeHistory(prior uint8, ok bool) uint8 {
	// Low five bits are the latest failures. Keep the probation bit until
	// recovery, even when the oldest failure falls out of the window.
	recent := (prior << 1) & (onProbation - 1)
	if !ok {
		recent |= 1
	}
	if prior&onProbation != 0 && recent&7 == 0 {
		return 0
	}
	if prior&onProbation != 0 || bits.OnesCount8(recent) >= 2 {
		recent |= onProbation
	}
	return recent
}

// Kept internal for existing callers; diagnostics use the exact same HTTP probe.
func probeURLTestHTTP(ctx context.Context, h Handler, testURL string) (int, error) {
	return ProbeHTTP(ctx, h, testURL)
}

// probeMemberWithRetry retries a member probe when the remote hysteria2/proxy
// server's own TCPResponse reports a transient local failure on its side
// (e.g. it briefly ran out of file descriptors resolving the test domain).
// That failure is unrelated to our link or our host, and a fresh attempt a
// moment later commonly succeeds once the remote server's condition clears.
func probeMemberWithRetry(parent context.Context, h Handler, testURL string) (int, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		ms, err := probeURLTestHTTP(ctx, h, testURL)
		cancel()
		if err == nil {
			return ms, nil
		}
		lastErr = err
		if !isTransientRemoteProbeError(err) {
			return 0, err
		}
		if attempt == 2 {
			break
		}
		select {
		case <-parent.Done():
			return 0, parent.Err()
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
	return 0, lastErr
}

// isTransientRemoteProbeError reports whether err is the remote server's own
// "TCPResponse" error text (sent back over the tunnel, see sing-quic/
// hysteria2's clientConn.Read) rather than a local dial/TLS failure.
func isTransientRemoteProbeError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "remote error") && strings.Contains(msg, "too many open files")
}

func pickURLTestMember(p plan.OutboundPlan, delays map[string]int, current string) string {
	tolerance := 50
	if p.URLTest != nil && p.URLTest.Tolerance > 0 {
		tolerance = p.URLTest.Tolerance
	}
	bestTag := ""
	bestMs := -1
	for _, m := range p.Members {
		ms, ok := delays[m]
		if !ok || ms <= 0 {
			continue
		}
		if bestMs < 0 || ms < bestMs {
			bestMs = ms
			bestTag = m
		}
	}
	if bestTag == "" {
		if current != "" {
			return current
		}
		if len(p.Members) > 0 {
			return p.Members[0]
		}
		return ""
	}
	if current != "" {
		if ms, ok := delays[current]; ok && ms > 0 && ms <= bestMs+tolerance {
			return current
		}
	}
	return bestTag
}

func parseDuration(raw string, def time.Duration) time.Duration {
	if raw == "" {
		return def
	}
	raw = strings.ToLower(strings.TrimSpace(raw))
	if strings.HasSuffix(raw, "d") {
		days, err := time.ParseDuration(strings.TrimSuffix(raw, "d") + "h")
		if err != nil || days <= 0 || days > (1<<63-1)/24 {
			return def
		}
		return days * 24
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return def
	}
	return d
}

func extractHostPort(rawURL string) string {
	if rawURL == "" {
		return "www.gstatic.com:443"
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		host := stringsTrimPrefix(rawURL, "https://")
		host = stringsTrimPrefix(host, "http://")
		if i := indexString(host, "/"); i >= 0 {
			host = host[:i]
		}
		if !stringsContains(host, ":") {
			return host + ":443"
		}
		return host
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func stringsTrimPrefix(s, prefix string) string {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):]
	}
	return s
}

func stringsContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
