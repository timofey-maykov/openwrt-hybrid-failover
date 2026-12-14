package outbound

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

func TestURLTestLogTransitions(t *testing.T) {
	for _, tc := range []struct {
		level      string
		stream     *os.File
		recoveries int
	}{
		{"", os.Stdout, 1},
		{"info", os.Stdout, 1},
		{"error", os.Stderr, 0},
		{"off", nil, 0},
	} {
		t.Run("level="+tc.level, func(t *testing.T) {
			u := newURLTestRunner(plan.OutboundPlan{URLTest: &plan.URLTestPlan{LogLevel: tc.level}}, nil)
			var out bytes.Buffer
			if tc.stream == nil {
				if u.probeLog != nil {
					t.Fatal("off still has a logger")
				}
			} else {
				if u.probeLog == nil || u.probeLog.Writer() != tc.stream {
					t.Fatal("wrong procd stream")
				}
				u.probeLog.SetOutput(&out)
			}
			u.logProbe("a", nil)
			u.logProbe("a", errors.New("dial: EOF"))
			u.logProbe("a", errors.New("dial: i/o timeout"))
			u.logProbe("b", errors.New("failed https://test.example/private/secret"))
			u.logProbe("a", nil)
			u.logProbe("a", nil)
			u.logProbe("b", errors.New("read: connection reset"))
			u.logProbe("a", errors.New("dial: EOF"))
			got := out.String()
			if tc.stream == nil {
				if len(u.down) != 0 {
					t.Fatal("off should not track outages")
				}
				return
			}
			if strings.Count(got, "a: dial: EOF") != 2 || strings.Count(got, "b: failed") != 1 ||
				strings.Count(got, "a: recovered") != tc.recoveries || strings.Count(got, "\n") != 3+tc.recoveries ||
				strings.Contains(got, "private") {
				t.Fatalf("unexpected probe log: %q", got)
			}
		})
	}
}
