package lanipv6

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run only in a disposable OpenWrt rootfs. Keep every UCI file and service
// isolated from the host. This also exercises the real uci -t commit path.
func TestOpenWrt(t *testing.T) {
	if os.Getenv("HF_DISPOSABLE_OPENWRT") != "1" {
		t.Skip("requires a disposable OpenWrt container")
	}
	if _, err := os.Stat("/.dockerenv"); err != nil {
		t.Fatal("refusing to run outside Docker")
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("/sbin/uci", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	write(filepath.Join(dir, "uci"), `#!/bin/sh
if [ "$1" = "-t" ] && [ "$3 $4" = "$FAIL_UCI" ]; then
	echo "simulated write failure" >&2
	exit 1
fi
exec /sbin/uci "$@"
`)
	write("/etc/init.d/odhcpd", "#!/bin/sh\n[ \"$FAIL_RESTART\" != 1 ]\n")
	write("/etc/config/hybrid-failover", "config settings 'settings'\n option source_network_interfaces 'br-home'\n")
	write("/etc/config/network", "config interface 'home'\n option device 'br-home'\n option ipv6 '1'\nconfig interface 'wan'\n option ipv6 '1'\n")
	write("/etc/config/dhcp", `config dnsmasq
config dhcp 'wan'
 option interface 'wan'
 option ra 'relay'
config dhcp
 option interface 'home'
 option ra 'server'
 option dhcpv6 'server'
 option ra_slaac '1'
 list ra_flags 'managed-config'
 list ra_flags 'other-config'
`)
	original := run("-N", "export", "dhcp")
	checkOriginal := func() {
		t.Helper()
		if run("get", "network.home.ipv6") != "1" || run("-N", "export", "dhcp") != original || run("changes") != "" {
			t.Fatal("configuration or deltas left after rollback")
		}
	}
	run("set", "dhcp.wan.ignore=1")
	if err := Configure(); err == nil || !strings.Contains(err.Error(), "pending edits") || !strings.Contains(run("changes"), "dhcp.wan.ignore") {
		t.Fatalf("pending change lost: %v", err)
	}
	run("revert", "dhcp.wan.ignore")
	checkOriginal()
	for _, failure := range []string{"set dhcp.@dhcp[1].ra=disabled", "commit dhcp"} {
		t.Setenv("FAIL_UCI", failure)
		if err := Configure(); err == nil || !strings.Contains(err.Error(), "simulated write failure") || !strings.Contains(err.Error(), strings.Split(failure, "=")[0]) {
			t.Fatalf("%s: %v", failure, err)
		}
		checkOriginal()
		if _, err := os.Stat(BackupPath); !os.IsNotExist(err) {
			t.Fatal("stale backup after rollback")
		}
	}
	t.Setenv("FAIL_UCI", "")
	t.Setenv("FAIL_RESTART", "1")
	if err := Configure(); err == nil || !strings.Contains(err.Error(), "odhcpd restart") {
		t.Fatalf("restart: %v", err)
	}
	checkOriginal()
	t.Setenv("FAIL_RESTART", "")
	if err := Configure(); err != nil {
		t.Fatal(err)
	}
	if run("get", "network.home.ipv6") != "0" || run("get", "dhcp.@dhcp[1].ra") != "disabled" || run("get", "dhcp.wan.ra") != "relay" || run("get", "network.wan.ipv6") != "1" {
		t.Fatal("incorrect scope")
	}
	t.Setenv("FAIL_RESTART", "1")
	if err := Configure(); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	t.Setenv("FAIL_RESTART", "")
	t.Setenv("FAIL_UCI", "commit dhcp")
	if err := Restore(); err == nil || run("get", "network.home.ipv6") != "0" {
		t.Fatalf("restore rollback: %v", err)
	}
	t.Setenv("FAIL_UCI", "")
	if err := Restore(); err != nil {
		t.Fatal(err)
	}
	checkOriginal()
	if _, err := os.Stat(BackupPath); !os.IsNotExist(err) {
		t.Fatal("stale backup")
	}
	if err := os.Remove("/etc/init.d/odhcpd"); err != nil {
		t.Fatal(err)
	}
	for _, dhcp := range []string{"config dnsmasq\n", "config dhcp 'pool'\n option interface 'home'\n option start '100'\n", ""} {
		if dhcp == "" {
			if err := os.Remove("/etc/config/dhcp"); err != nil {
				t.Fatal(err)
			}
		} else {
			write("/etc/config/dhcp", dhcp)
		}
		if err := Configure(); err != nil {
			t.Fatal(err)
		}
		if err := Restore(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile("/etc/config/dhcp"); string(got) != dhcp {
			t.Fatal("modified IPv4-only configuration")
		}
	}
}
