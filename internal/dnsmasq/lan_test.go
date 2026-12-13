package dnsmasq

import (
	"slices"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestRenamedLANAddress(t *testing.T) {
	n, err := uci.Parse("config interface 'home'\n option device 'br-lan'\n list ipaddr '192.168.8.1/24'\n")
	if err != nil {
		t.Fatal(err)
	}
	if addr := lanAddress(uci.LANInterfaces(nil, n, nil)); addr != "192.168.8.1" {
		t.Fatal(addr)
	}
}

func TestRestorePreservesDHCP(t *testing.T) {
	saved, _ := uci.Parse("config dnsmasq\n list server '1.1.1.1'\nconfig dhcp 'home'\n option ra 'disabled'\n")
	current, _ := uci.Parse("config dnsmasq\n list server '127.0.0.42'\n option noresolv '1'\nconfig dhcp 'home'\n option ra 'server'\n")
	changes, err := restoreChanges(current, saved)
	if err != nil || len(changes) != 2 || changes[0].Key != "dhcp.@dnsmasq[0].server" || !slices.Equal(changes[0].After.List, []string{"1.1.1.1"}) || changes[1].Key != "dhcp.@dnsmasq[0].noresolv" {
		t.Fatalf("restore: %v %v", changes, err)
	}
}
