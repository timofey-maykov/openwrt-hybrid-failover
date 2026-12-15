package chanmetrics

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func reading(key string, rx, tx, conns uint64, active int64, delay int) Reading {
	return Reading{Channel: Channel{Key: key}, RxBytes: rx, TxBytes: tx, Conns: conns, Active: active, DelayMs: delay}
}

func TestSamplerRatesAndReset(t *testing.T) {
	s := NewSampler()
	t0 := time.Unix(1_800_000_000, 0)
	s.Add(t0, []Reading{reading("m/a", 1000, 500, 1, 1, 80)})
	s.Add(t0.Add(2*time.Second), []Reading{reading("m/a", 5000, 2500, 3, 2, 80)})
	// counter reset (engine restart): the new value is the delta
	s.Add(t0.Add(4*time.Second), []Reading{reading("m/a", 400, 200, 1, 1, -1), reading("m/b", 10, 10, 0, 0, 0)})
	f := s.Fine()
	if len(f.T) != 2 {
		t.Fatalf("points %d, want 2 (first round only primes)", len(f.T))
	}
	a := f.Series["m/a"]
	if a.Rx[0] != 2000 || a.Tx[0] != 1000 || a.New[0] != 100 || a.Active[0] != 2 {
		t.Fatalf("first point %+v", a)
	}
	if a.Rx[1] != 200 || a.Delay[1] != -1 {
		t.Fatalf("after reset %+v", a)
	}
	b := f.Series["m/b"]
	if len(b.Rx) != 2 || b.Rx[0] != 0 {
		t.Fatalf("late channel must be padded: %+v", b)
	}
}

func TestSamplerMinuteRing(t *testing.T) {
	s := NewSampler()
	t0 := time.Unix(1_800_000_000, 0).Truncate(time.Minute)
	var rx uint64
	closed := 0
	for i := 0; i <= 31; i++ {
		rx += 2000
		if s.Add(t0.Add(time.Duration(i)*2*time.Second), []Reading{reading("m/a", rx, 0, 0, int64(i%5), 50)}) {
			closed++
		}
	}
	if closed != 1 {
		t.Fatalf("closed minutes %d", closed)
	}
	c := s.Coarse()
	if len(c.T) != 1 || c.Series["m/a"].Rx[0] != 1000 || c.Series["m/a"].Active[0] != 4 || c.Series["m/a"].Delay[0] != 50 {
		t.Fatalf("coarse %+v %+v", c.T, c.Series["m/a"])
	}
}

func TestRingTrim(t *testing.T) {
	r := newRing(3)
	for i := int64(1); i <= 5; i++ {
		r.push(i, map[string][5]int64{"k": {i, 0, 0, 0, 0}})
	}
	if len(r.t) != 3 || r.t[0] != 3 || r.series["k"].Rx[0] != 3 {
		t.Fatalf("trim %v %v", r.t, r.series["k"].Rx)
	}
}

func TestWriteMonitor(t *testing.T) {
	s := NewSampler()
	start := time.Unix(1800000000, 0)
	s.Add(start, []Reading{reading("m/a", 100, 50, 1, 1, 42)})
	r := reading("m/a", 1100, 450, 4, 2, 42)
	r.Name = "private-label"
	r.MetricName, r.Subscription, r.Excluded = "West", "Lab", true
	r.Held, r.Paused, r.Up, r.CheckedAt = true, true, true, start.Unix()+1
	s.Add(start.Add(Step), []Reading{r})
	path := t.TempDir() + "/run/monitor.json"
	if err := WriteMonitor(path, s.Fine()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Updated  int64
		Channels map[string]struct {
			Totals
			Name, Subscription string
			Excluded           bool
			RX                 int64 `json:"rx_rate"`
			TX                 int64 `json:"tx_rate"`
			New                int64 `json:"new_rate"`
		}
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	c := m.Channels["m/a"]
	if c.Name != r.MetricName || c.Subscription != r.Subscription || !c.Excluded {
		t.Fatalf("missing monitor metadata: %s", b)
	}
	if strings.Contains(string(b), r.Name) || m.Updated != start.Unix()+2 || len(m.Channels) != 1 || c.RX != 500 || c.TX != 200 || c.New != 150 || !c.Up || !c.Held || !c.Paused || c.CheckedAt != r.CheckedAt || c.Delay != 42 || c.Active != 2 || c.Totals.Rx != 1100 {
		t.Fatalf("monitor: %s", b)
	}
}
