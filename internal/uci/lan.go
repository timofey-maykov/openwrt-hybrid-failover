package uci

import (
	"slices"
	"strings"
)

// LANInterfaces returns logical networks in configuration order. An explicit
// ingress list takes precedence. Never guess from the first static address.
func LANInterfaces(settings *Section, network, firewall *Package) []*Section {
	sources := strings.Fields(settings.Get("source_network_interfaces", ""))
	zones := make(map[string]string)
	for _, id := range firewall.SectionNamesOrdered("zone") {
		z := firewall.Section(id)
		for _, name := range append(z.GetList("network"), strings.Fields(z.Get("network", ""))...) {
			zones[name] = z.Get("name", "")
		}
	}
	var selected, fallback []*Section
	for _, name := range network.SectionNamesOrdered("interface") {
		s := network.Section(name)
		if name == "loopback" || name == "wan" || name == "wan6" || zones[name] == "wan" ||
			strings.HasPrefix(name, "@") || s.Get("proto", "") == "dhcpv6" {
			continue
		}
		devices := Devices(s)
		if len(sources) == 0 {
			if name == "lan" || slices.Contains(devices, "br-lan") {
				selected = append(selected, s)
			} else if zones[name] == "lan" {
				fallback = append(fallback, s)
			}
			continue
		}
		for _, src := range sources {
			if src == name || slices.Contains(devices, src) {
				selected = append(selected, s)
				break
			}
		}
	}
	if len(selected) == 0 {
		return fallback
	}
	return selected
}

func Devices(s *Section) []string {
	if d := s.Get("device", ""); d != "" {
		return []string{d}
	}
	if s.Get("type", "") == "bridge" {
		return []string{"br-" + s.Name}
	}
	return append(s.GetList("ifname"), strings.Fields(s.Get("ifname", ""))...)
}

func LocalLAN(settings *Section) []*Section {
	network, _ := Load("/etc/config/network")
	firewall, _ := Load("/etc/config/firewall")
	return LANInterfaces(settings, network, firewall)
}
