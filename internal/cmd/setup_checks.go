package cmd

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
)

// Only stable codes cross the RPC boundary. Command output can contain
// private configuration and must never be used as an error message.
func setupChecks() []string {
	return checkSetupSystem(func(path string) bool {
		_, err := exec.LookPath(path)
		return err == nil
	}, func(module string) bool {
		_, err := os.Stat("/sys/module/" + module)
		return err == nil
	}, func(name string, args ...string) bool {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, name, args...).Run() == nil
	})
}

func checkSetupSystem(has, loaded func(string) bool, run func(string, ...string) bool) []string {
	var issues []string
	for _, tool := range []struct{ path, code string }{
		{"uci", "missing_uci"}, {"ip", "missing_ip"}, {"crontab", "missing_crontab"},
		{paths.CoreInit, "missing_init"}, {"/etc/init.d/dnsmasq", "missing_dnsmasq"},
	} {
		if !has(tool.path) {
			issues = append(issues, tool.code)
		}
	}
	if !has("nft") {
		return append(issues, "missing_nft")
	}
	if !run("nft", "list", "tables") {
		return append(issues, "nft_tables")
	}
	// Hybrid Failover uses tproxy, never the nftables socket expression.
	// Some images have TPROXY built in and no loadable module or sysfs entry.
	if !loaded("nft_tproxy") && !(has("modprobe") && run("modprobe", "nft_tproxy")) {
		const check = "add table inet hf_setup_check; add chain inet hf_setup_check test; " +
			"add rule inet hf_setup_check test meta l4proto tcp tproxy ip to 127.0.0.1:1602; " +
			"add rule inet hf_setup_check test meta l4proto udp tproxy ip to 127.0.0.1:1602"
		if !run("nft", "-c", check) {
			issues = append(issues, "nft_tproxy")
		}
	}
	return issues
}
