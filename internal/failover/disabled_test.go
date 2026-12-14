package failover

import (
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestIgnoreDisabledSections(t *testing.T) {
	pkg, err := uci.Parse(`
config section 'vpn'
 option enabled '0'
 option connection_type 'vpn'
 option failover_vpn_enabled '1'
 list failover_proxy_links 'socks5://localhost:1000'
config section 'extra'
 option enabled '0'
 option connection_type 'proxy'
 option proxy_config_type 'urltest'
 list urltest_proxy_links 'socks5://localhost:1001'
config section 'main'
 option connection_type 'proxy'
 option proxy_config_type 'urltest'
 list failover_proxy_links 'socks5://localhost:1002'
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := loadManagedSections(pkg); len(got) != 1 || got[0].Section != "main" {
		t.Fatalf("managed: %+v", got)
	}
	for _, name := range []string{"vpn", "extra"} {
		if _, err := SelectorMembers(pkg, name); err == nil {
			t.Fatalf("disabled selector: %s", name)
		}
	}
}
