package lanipv6

import (
	"slices"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func config(t *testing.T, raw string) *uci.Package {
	t.Helper()
	p, err := uci.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSelectLAN(t *testing.T) {
	network := config(t, `config interface 'loopback'
 option device 'lo'
config interface 'uplink'
 option device 'eth0'
config interface 'home'
 option device 'br-home'
config interface 'guest'
 option ifname 'eth2 eth3'
config interface 'home6'
 option device 'br-home'
 option proto 'dhcpv6'`)
	firewall := config(t, `config zone
 option name 'lan'
 list network 'home'
config zone
 option name 'wan'
 list network 'uplink'`)
	for _, tc := range []struct {
		sources string
		want    []string
	}{
		{"", []string{"home"}},
		{"br-home eth3 home", []string{"home", "guest"}},
		{"guest", []string{"guest"}},
		{"lo eth0 unknown", nil},
	} {
		var got []string
		settings := &uci.Section{Options: map[string]string{"source_network_interfaces": tc.sources}}
		for _, n := range uci.LANInterfaces(settings, network, firewall) {
			got = append(got, n.Name)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("sources %q: %v, want %v", tc.sources, got, tc.want)
		}
	}
	if got := uci.LANInterfaces(nil, network, nil); len(got) != 0 {
		t.Fatal("guessed LAN without a match")
	}
}

func TestAnonymousRestoreByInterface(t *testing.T) {
	n := config(t, "config interface 'home'\n option device 'br-lan'\n")
	d := config(t, `config dhcp 'lan'
 option interface 'wan'
 option ra 'relay'
config dhcp
 option interface 'home'
 option ra 'server'
 list ra_flags 'other-config'`)
	changes, saved, err := plan(n, d, uci.LANInterfaces(nil, n, nil), nil)
	if err != nil || len(changes) != 3 || changes[1].Key != "dhcp.@dhcp[1].ra" || changes[2].Key != "dhcp.@dhcp[1].ra_flags" {
		t.Fatalf("disable: %v %v", changes, err)
	}
	n = config(t, "config interface 'home'\n option ipv6 '0'\n")
	d = config(t, `config dhcp
 option interface 'home'
 option ra 'disabled'
config dhcp
 option interface 'wan'
 option ra 'relay'`)
	undo, remaining, err := plan(n, d, nil, saved)
	if err != nil || len(remaining) != 0 || len(undo) != 3 || undo[1].Key != "dhcp.@dhcp[0].ra" || undo[1].After.Text != "server" || !slices.Equal(undo[2].After.List, []string{"other-config"}) {
		t.Fatalf("restore: %v %v", undo, err)
	}
}

func TestLegacyBackupAndNoDHCP(t *testing.T) {
	old, err := decodeBackup([]byte("network.lan.ipv6=1\ndhcp.lan.dhcpv6=server\ndhcp.lan.ra=server\nlist.dhcp.lan.ra_flags=managed-config\nlist.dhcp.lan.ra_flags=other-config\n"))
	if err != nil {
		t.Fatal(err)
	}
	n := config(t, "config interface 'lan'\n option ipv6 '0'\n")
	d := config(t, "config dhcp 'lan'\n option ra 'disabled'\n option dhcpv6 'disabled'\n")
	undo, _, err := plan(n, d, nil, old)
	if err != nil || len(undo) != 4 || !slices.Equal(undo[3].After.List, []string{"managed-config", "other-config"}) {
		t.Fatalf("legacy: %v %v", undo, err)
	}
	for _, pool := range []*uci.Package{nil, config(t, "config dhcp 'lan'\n option start '100'\n")} {
		changes, next, err := plan(n, pool, uci.LANInterfaces(nil, n, nil), nil)
		if err != nil || len(changes) != 0 || len(next) != 0 {
			t.Fatalf("unexpected change: %v %v", changes, err)
		}
	}
}
