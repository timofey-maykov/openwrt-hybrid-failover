package cmd

import (
	"testing"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/delayhistory"
)

func TestFailoverEvidence(t *testing.T) {
	now := time.Now()
	samples := []delayhistory.Sample{{Time: now.Add(-time.Minute), Held: true}, {Time: now.Add(-30 * time.Second)}, {Time: now}}
	rows := []delayhistory.ChannelHistory{{Channel: "a", Samples: samples}}
	if !failedRecently(rows, "a", now, time.Time{}) || failedRecently(rows, "b", now, time.Time{}) || failedRecently(rows, "a", now.Add(5*time.Minute), time.Time{}) || failedRecently(rows, "a", now, now.Add(-10*time.Second)) {
		t.Fatal("wrong channel or stale history")
	}
	samples[1].OK = true
	if failedRecently(rows, "a", now, time.Time{}) {
		t.Fatal("interrupted failure streak")
	}
	samples[1].OK = false
	samples[2].Held = true
	if failedRecently(rows, "a", now, time.Time{}) {
		t.Fatal("ignored outage threshold")
	}
}
