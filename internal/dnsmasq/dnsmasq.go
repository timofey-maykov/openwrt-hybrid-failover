package dnsmasq

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lanipv6"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

const (
	BackupPath  = "/etc/hybrid-failover/dnsmasq-dhcp.bak"
	DNSUpstream = plan.DNSListenAddr
	resolvPath  = "/tmp/resolv.conf"
)

const backupPath = BackupPath

func engineServer() string {
	return DNSUpstream + "#" + strconv.Itoa(plan.DNSListenPort)
}

// Configure redirects LAN DNS to the native engine via dnsmasq.
func Configure() error {
	return uci.WithConfigLock(func() error {
		current, err := uci.Export("dhcp")
		if err != nil {
			return err
		}
		server, err := firstDNSMasq(current)
		if err != nil {
			return err
		}
		if err := uci.CheckPending("dhcp"); err != nil {
			return err
		}
		if _, err := os.Stat(backupPath); os.IsNotExist(err) {
			if err := os.MkdirAll("/etc/hybrid-failover", 0o755); err != nil {
				return err
			}
			out, err := exec.Command("uci", "-N", "export", "dhcp").Output()
			if err != nil {
				return fmt.Errorf("uci export dhcp: %w", err)
			}
			tmp := RestoreApplyTempPath()
			defer os.Remove(tmp)
			if err := os.WriteFile(tmp, out, 0o600); err != nil {
				return err
			}
			if err := os.Rename(tmp, backupPath); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		saved, err := uci.Load(backupPath)
		if err != nil {
			return err
		}
		original, err := firstDNSMasq(saved)
		if err != nil {
			return err
		}
		changes := forwardingChanges(server, original, lanipv6.ShouldDisable(paths.UCIConfig))
		if err := changes.Apply(restartDNSMasq); err != nil {
			return err
		}
		if err := EnsureRunning(); err != nil {
			return err
		}
		return EnsureLocalResolvIfNeeded()
	})
}

func forwardingChanges(server, original *uci.Section, filterAAAA bool) uci.Changes {
	var changes uci.Changes
	changes.Set("dhcp", server, "server", uci.Value{List: []string{engineServer()}})
	changes.Set("dhcp", server, "noresolv", uci.Value{Text: "1"})
	// Older versions replaced all excluded interfaces with lo. Undo only
	// that legacy override on upgrade, preserving user exclusions.
	if legacyLoopbackOverride(server) {
		changes.Set("dhcp", server, "notinterface", original.Value("notinterface"))
	}
	var filter uci.Value
	if filterAAAA {
		filter.Text = "1"
	}
	changes.Set("dhcp", server, "filter_aaaa", filter)
	return changes
}

func legacyLoopbackOverride(server *uci.Section) bool {
	return (server.Get("server", "") == DNSUpstream || slices.Equal(server.GetList("server"), []string{DNSUpstream})) &&
		slices.Equal(server.GetList("notinterface"), []string{"lo"})
}

func firstDNSMasq(pkg *uci.Package) (*uci.Section, error) {
	names := pkg.SectionNamesOrdered("dnsmasq")
	if len(names) == 0 {
		return nil, fmt.Errorf("no dnsmasq section in dhcp")
	}
	return pkg.Section(names[0]), nil
}

func restartDNSMasq() error {
	if err := exec.Command("/etc/init.d/dnsmasq", "restart").Run(); err != nil {
		return fmt.Errorf("dnsmasq restart: %w", err)
	}
	return nil
}

// OpenWrt manages resolv.conf. Only override its loopback resolver if the
// user's own dnsmasq configuration explicitly excludes loopback.
func EnsureLocalResolvIfNeeded() error {
	excluded, err := exec.Command("uci", "-q", "get", "dhcp.@dnsmasq[0].notinterface").Output()
	if err != nil || !slices.Contains(strings.Fields(string(excluded)), "lo") || !resolvNeedsFix() {
		return nil
	}
	return ensureLocalResolvPersist()
}

// EnsureRunning starts dnsmasq when it is not running (LAN DNS must not stay down after engine restarts).
func EnsureRunning() error {
	out, err := exec.Command("pidof", "dnsmasq").CombinedOutput()
	if err == nil && len(strings.TrimSpace(string(out))) > 0 {
		return nil
	}
	return exec.Command("/etc/init.d/dnsmasq", "start").Run()
}

// UsesEngineUpstream reports whether dnsmasq is configured to forward to the native engine DNS.
func UsesEngineUpstream() bool {
	out, err := exec.Command("uci", "-q", "get", "dhcp.@dnsmasq[0].server").CombinedOutput()
	if err != nil {
		return false
	}
	return usesEngineUpstream(string(out))
}

func usesEngineUpstream(raw string) bool {
	for _, server := range strings.Fields(raw) {
		if server == DNSUpstream || server == engineServer() {
			return true
		}
	}
	return false
}

// LANForwardingOK excludes the pre-1.7.95 upstream without a port.
func LANForwardingOK() bool {
	server, err := exec.Command("uci", "-q", "get", "dhcp.@dnsmasq[0].server").Output()
	if err != nil || strings.TrimSpace(string(server)) != engineServer() {
		return false
	}
	noresolv, err := exec.Command("uci", "-q", "get", "dhcp.@dnsmasq[0].noresolv").Output()
	return err == nil && strings.TrimSpace(string(noresolv)) == "1"
}

// Restore only the options we manage. Importing the whole dhcp backup would
// also undo LAN IPv6 restores and overwrite unrelated DHCP edits.
func Restore() error {
	if _, err := os.Stat(backupPath); os.IsNotExist(err) {
		return nil
	}
	return uci.WithConfigLock(func() error {
		data, err := os.ReadFile(backupPath)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		saved, err := uci.Parse(string(data))
		if err != nil {
			return err
		}
		current, err := uci.Export("dhcp")
		if err != nil {
			return err
		}
		changes, err := restoreChanges(current, saved)
		if err != nil {
			return err
		}
		if err := changes.Apply(restartDNSMasq); err != nil {
			return err
		}
		return os.Remove(backupPath)
	})
}

func restoreChanges(current, saved *uci.Package) (uci.Changes, error) {
	server, err := firstDNSMasq(current)
	if err != nil {
		return nil, err
	}
	original, err := firstDNSMasq(saved)
	if err != nil {
		return nil, err
	}
	var changes uci.Changes
	keys := []string{"server", "noresolv", "filter_aaaa"}
	if legacyLoopbackOverride(server) {
		keys = append(keys, "notinterface")
	}
	for _, key := range keys {
		changes.Set("dhcp", server, key, original.Value(key))
	}
	return changes, nil
}

func ensureLocalResolvOnce() error {
	lanIP := lanIPAddress()
	if lanIP == "" {
		return fmt.Errorf("dnsmasq: no LAN nameserver address")
	}
	body := "search lan\nnameserver " + lanIP + "\n"
	return os.WriteFile(resolvPath, []byte(body), 0o644)
}

func ensureLocalResolvPersist() error {
	var lastErr error
	for i := 0; i < 8; i++ {
		if err := ensureLocalResolvOnce(); err != nil {
			lastErr = err
		} else if !resolvNeedsFix() {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	if lastErr != nil {
		return lastErr
	}
	return ensureLocalResolvOnce()
}

func resolvNeedsFix() bool {
	lanIP := lanIPAddress()
	if lanIP == "" || lanIP == "127.0.0.1" {
		return false
	}
	data, err := os.ReadFile(resolvPath)
	if err != nil {
		return true
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return true
	}
	return !strings.Contains(content, "nameserver "+lanIP)
}

func lanIPAddress() string {
	pkg, _ := uci.Load(paths.UCIConfig)
	return lanAddress(uci.LocalLAN(pkg.Section("settings")))
}

func lanAddress(networks []*uci.Section) string {
	for _, sec := range networks {
		for _, addr := range append(sec.GetList("ipaddr"), strings.Fields(sec.Get("ipaddr", ""))...) {
			if ip := net.ParseIP(stripCIDR(addr)); ip.To4() != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
				return ip.String()
			}
		}
	}
	return ""
}

// stripCIDR turns "192.168.1.1/24" (the OpenWrt 25.12 default) into "192.168.1.1".
func stripCIDR(addr string) string {
	return strings.TrimSpace(strings.Split(strings.TrimSpace(addr), "/")[0])
}

// RestoreApplyTempPath returns the temp file path used during Restore.
func RestoreApplyTempPath() string {
	return backupPath + ".apply"
}
