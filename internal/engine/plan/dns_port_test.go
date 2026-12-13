package plan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestDNSPortTracksManualMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	var previous string
	for _, tc := range []struct {
		manual string
		port   int
		addr   string
	}{
		{"0", 16053, "127.0.0.42:16053"},
		{"1", 53, "127.0.0.42:53"},
	} {
		data := "config settings 'settings'\n option dont_touch_dhcp '" + tc.manual + "'\nconfig section 'glob'\n option connection_type 'block'\n"
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		pkg, err := uci.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		p, err := CompilePlan(pkg)
		if err != nil {
			t.Fatal(err)
		}
		if p.DNS.ListenPort != tc.port || DNSAddress(path) != tc.addr || Hash(p) == previous {
			t.Fatalf("mode %s: port %d, addr %s", tc.manual, p.DNS.ListenPort, DNSAddress(path))
		}
		previous = Hash(p)
	}
}
