package plan

import (
	"net"
	"strconv"
	"strings"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

const ModeNative = "native"
const ModeSingbox = "singbox"

// Manual installations already forward to port 53. Managed installs use
// a separate port even when dnsmasq listens on all loopback addresses.
func DNSPort(pkg *uci.Package) int {
	if pkg.Section("settings").GetBool("dont_touch_dhcp", false) {
		return ManualDNSPort
	}
	return DNSListenPort
}

func DNSAddress(path string) string {
	if path == "" {
		path = paths.UCIConfig
	}
	pkg, _ := uci.Load(path)
	return net.JoinHostPort(DNSListenAddr, strconv.Itoa(DNSPort(pkg)))
}

func EngineMode(pkg *uci.Package) string {
	if pkg == nil {
		return ModeNative
	}
	settings := pkg.Section("settings")
	if settings == nil {
		return ModeNative
	}
	mode := strings.TrimSpace(settings.Get("engine_mode", ModeNative))
	if mode == ModeNative {
		return ModeNative
	}
	return ModeSingbox
}

func NativeEnabled(pkg *uci.Package) bool {
	return EngineMode(pkg) == ModeNative
}

func LoadEngineMode() string {
	pkg, err := uci.Load(paths.UCIConfig)
	if err != nil {
		return ModeNative
	}
	return EngineMode(pkg)
}
