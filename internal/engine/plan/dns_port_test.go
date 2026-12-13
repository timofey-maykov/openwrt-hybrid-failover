package plan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestDNSAddressStableAcrossManualMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	var previous string
	for _, manual := range []string{"0", "1"} {
		data := "config settings 'settings'\n option dont_touch_dhcp '" + manual + "'\nconfig section 'glob'\n option connection_type 'block'\n"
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
		if p.DNS.Manual != (manual == "1") || p.DNS.ListenPort != 16053 || DNSAddress() != "127.0.0.42:16053" || Hash(p) == previous {
			t.Fatalf("mode %s: port %d, addr %s", manual, p.DNS.ListenPort, DNSAddress())
		}
		previous = Hash(p)
	}
}
