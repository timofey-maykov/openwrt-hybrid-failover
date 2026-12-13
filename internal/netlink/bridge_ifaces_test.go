package netlink

import (
	"slices"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestSourceDevices(t *testing.T) {
	networks := []*uci.Section{{Name: "home", Options: map[string]string{"device": "br-home"}}}
	for input, want := range map[string][]string{
		"":             {"br-home"},
		"home eth1.20": {"br-home", "eth1.20"},
		"br-home":      {"br-home"},
	} {
		settings := &uci.Section{Options: map[string]string{"source_network_interfaces": input}}
		if got := sourceDevices(settings, networks); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", input, got, want)
		}
	}
}

func TestExpandSourceIfacesDedupes(t *testing.T) {
	got := expandSourceIfaces([]string{"br-lan", "br-lan", " phy0-ap0 "})
	if len(got) != 2 || got[0] != "br-lan" || got[1] != "phy0-ap0" {
		t.Fatalf("expandSourceIfaces() = %v, want [br-lan phy0-ap0]", got)
	}
}

func TestExpandSourceIfacesKeepsNonBridge(t *testing.T) {
	got := expandSourceIfaces([]string{"eth0"})
	if len(got) != 1 || got[0] != "eth0" {
		t.Fatalf("expandSourceIfaces() = %v, want [eth0]", got)
	}
}
