package engine

import (
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/chanmetrics"
)

func TestPublishAvailabilityTransition(t *testing.T) {
	var previous []chanmetrics.Reading
	for _, d := range []int{0, 50, -1, 60} {
		current := []chanmetrics.Reading{{DelayMs: d, Up: d >= 0}}
		if !availabilityChanged(previous, current) {
			t.Fatalf("missed transition to %d", d)
		}
		previous = current
	}
	if availabilityChanged(previous, []chanmetrics.Reading{{DelayMs: 40, Up: true}}) {
		t.Fatal("published ordinary latency change")
	}
}
