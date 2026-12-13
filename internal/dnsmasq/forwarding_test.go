package dnsmasq

import (
	"slices"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestUsesEngineUpstream(t *testing.T) {
	for input, want := range map[string]bool{
		"127.0.0.42":               true,
		"127.0.0.42#16053\n":       true,
		"9.9.9.9 127.0.0.42#16053": true,
		"127.0.0.42#5300":          false,
		"/example.org/127.0.0.42":  false,
		"":                         false,
	} {
		if usesEngineUpstream(input) != want {
			t.Errorf("unexpected upstream detection for %q", input)
		}
	}
}

func TestManagedDNSUpgrade(t *testing.T) {
	old, _ := uci.Parse("config dnsmasq\n list server '127.0.0.42'\n list notinterface 'lo'\n option noresolv '1'\n")
	backup, _ := uci.Parse("config dnsmasq\n list notinterface 'guest'\n")
	server, _ := firstDNSMasq(old)
	original, _ := firstDNSMasq(backup)
	changes := forwardingChanges(server, original, false)
	if len(changes) != 2 || changes[0].Key != "dhcp.@dnsmasq[0].server" || !slices.Equal(changes[0].After.List, []string{"127.0.0.42#16053"}) || !slices.Equal(changes[1].After.List, []string{"guest"}) {
		t.Fatalf("upgrade: %+v", changes)
	}
	server.Lists["server"] = []string{engineServer()}
	server.Lists["notinterface"] = []string{"guest", "vpn"}
	if changes := forwardingChanges(server, original, false); len(changes) != 0 {
		t.Fatalf("unexpected restart: %+v", changes)
	}
	changes, err := restoreChanges(old, backup)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if c.Key == "dhcp.@dnsmasq[0].notinterface" {
			t.Fatal("restore overwrote user exclusions")
		}
	}
}
