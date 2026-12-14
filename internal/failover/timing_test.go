package failover

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/notify"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/policy"
)

type timingBackend struct {
	Backend
	active, member string
	unavailable    bool
}

func (b *timingBackend) ActiveOutbound(_ context.Context, tag string) (string, error) {
	if b.unavailable {
		return "", errors.New("no selector")
	}
	if tag == "glob-urltest-out" {
		return b.member, nil
	}
	return b.active, nil
}

func TestURLTestTiming(t *testing.T) {
	oldState, oldHistory := paths.FailoverStateFile, paths.HistoryFile
	paths.FailoverStateFile = filepath.Join(t.TempDir(), "state")
	paths.HistoryFile = filepath.Join(t.TempDir(), "history")
	t.Cleanup(func() { paths.FailoverStateFile, paths.HistoryFile = oldState, oldHistory })
	sec := SectionConfig{Section: "glob", Policy: policy.Fastest, SelectorTag: "glob-out", URLTestTag: "glob-urltest-out"}
	b := &timingBackend{active: sec.URLTestTag}
	c := &Controller{}
	a, z := "glob-1-out", "glob-2-out"
	start := time.Now().UTC().Add(-3 * time.Minute)
	switched := start.Add(time.Minute)
	poll := func(sel outbound.URLTestSelection) SectionRuntime {
		return c.pollSection(context.Background(), b, sec, map[string]engine.SectionRuntime{"glob": {URLTestMember: sel.Member, Selection: sel}})
	}
	first := outbound.URLTestSelection{Member: a, Since: start}
	r := poll(first)
	if !r.ActiveSince.Equal(start) || !r.LastSwitchAt.IsZero() || r.Active != sec.URLTestTag {
		t.Fatal(r)
	}
	if err := writeRuntimeState([]SectionRuntime{r}); err != nil {
		t.Fatal(err)
	}
	c = &Controller{}
	c.hydrateStatesOnStart()
	if r = poll(first); !r.ActiveSince.Equal(start) || !r.LastSwitchAt.IsZero() {
		t.Fatal(r)
	}
	if r = poll(outbound.URLTestSelection{}); r.URLTestMember != a || !r.ActiveSince.Equal(start) {
		t.Fatal(r)
	}
	second := outbound.URLTestSelection{Member: z, Previous: a, Reason: "urltest faster", Since: switched, LastSwitch: switched}
	b.unavailable = true
	if r = poll(second); !r.LastSwitchAt.IsZero() || r.URLTestMember != a {
		t.Fatal(r)
	}
	b.unavailable = false
	for i := 0; i < 2; i++ {
		r = poll(second)
		if r.URLTestMember != z || !r.ActiveSince.Equal(switched) || !r.LastSwitchAt.Equal(switched) {
			t.Fatal(r)
		}
	}
	if err := writeRuntimeState([]SectionRuntime{r}); err != nil {
		t.Fatal(err)
	}
	c = &Controller{}
	c.hydrateStatesOnStart()
	if r = poll(second); r.LastSwitchReason != "urltest faster" || !r.ActiveSince.Equal(switched) || !r.LastSwitchAt.Equal(switched) {
		t.Fatal(r)
	}
	// A second switch back to z can happen between controller polls.
	second.LastSwitch = switched.Add(time.Minute)
	second.Since = second.LastSwitch
	if r = poll(second); !r.LastSwitchAt.Equal(second.LastSwitch) {
		t.Fatal(r)
	}
	history, err := notify.ReadHistory(0)
	if err != nil || len(history) != 2 || history[0].Reason != "urltest faster" || history[0].From != a || history[0].To != z || !history[0].Time.Equal(switched) {
		t.Fatal(history, err)
	}
	// Legacy API returns the member in a separate group lookup.
	c = &Controller{}
	b.member = a
	r = c.pollSection(context.Background(), b, sec, nil)
	if r.ActiveSince.IsZero() || !r.LastSwitchAt.IsZero() || r.URLTestMember != a {
		t.Fatal(r)
	}
	b.member = z
	r = c.pollSection(context.Background(), b, sec, nil)
	if r.LastSwitchAt.IsZero() || r.URLTestMember != z {
		t.Fatal(r)
	}
}
