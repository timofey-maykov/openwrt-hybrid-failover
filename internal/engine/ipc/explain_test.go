package ipc

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/router"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
)

func TestExplainSocket(t *testing.T) {
	// Unix socket names on macOS have a short length limit.
	dir, err := os.MkdirTemp("/tmp", "hf-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	old := paths.EngineRuntimeFile
	defer func() { paths.EngineRuntimeFile = old }()
	paths.EngineRuntimeFile = filepath.Join(dir, "runtime.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := ServeExplain(ctx, func(host string, watch bool, source string) router.Explanation {
		return router.Explanation{Rule: host, Section: source, Direct: watch}
	}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(socket()); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	for _, host := range []string{"", "a..b", "-a.b", "1.2.3.4", "a.b/path", "https://example.com"} {
		if _, err := Explain(host, false, ""); err == nil {
			t.Fatalf("accepted %q", host)
		}
	}
	for _, watch := range []bool{false, true} {
		got, err := Explain(" Demo.Example. ", watch, "192.168.1.20")
		if err != nil || got.Rule != "demo.example" || got.Section != "192.168.1.20" || got.Direct != watch {
			t.Fatal(got, err)
		}
	}
}
