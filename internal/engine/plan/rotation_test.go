package plan_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestRotateOnlyVLESSPorts(t *testing.T) {
	compile := func(raw string) *plan.Plan {
		t.Helper()
		pkg, err := uci.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		p, err := plan.CompilePlan(pkg)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	raw := fmt.Sprintf(bindingsConf, "balance")
	old := compile(raw)
	next := compile(strings.ReplaceAll(raw, ":443?", ":8443?"))
	before := plan.Hash(next)
	if changes := plan.VLESSRotations(old, next); len(changes) != 2 || plan.Hash(next) != before {
		t.Fatal("expected two rotations without mutating the input")
	}
	if len(plan.VLESSRotations(old, old)) != 0 {
		t.Fatal("identical plans are not port rotations")
	}
	next.Bindings[0].Missing = true
	if len(plan.VLESSRotations(old, next)) > 0 {
		t.Fatal("changed binding must force normal reload")
	}
	for _, change := range []string{"b.example.com:8443?", "a.example.com:443?", "a.example.com:8443?extra=1&"} {
		modified := compile(strings.Replace(raw, "a.example.com:443?", change, 1))
		if len(plan.VLESSRotations(old, modified)) > 0 {
			t.Fatalf("unexpected rotation for %q", change)
		}
	}
}
