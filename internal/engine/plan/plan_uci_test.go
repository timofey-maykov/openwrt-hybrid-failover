package plan_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestCompilePlanFromExamples(t *testing.T) {
	root := filepath.Join("..", "..", "..", "examples", "testdata")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Skip("examples/testdata not found:", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") {
			continue
		}
		path := filepath.Join(root, e.Name())
		t.Run(e.Name(), func(t *testing.T) {
			pkg, err := uci.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			p, err := plan.CompilePlan(pkg)
			if err != nil {
				t.Fatal(err)
			}
			if err := plan.ValidatePlan(p); err != nil {
				t.Fatal(err)
			}
			if len(p.Outbounds) == 0 {
				t.Fatal("expected outbounds")
			}
		})
	}
}

func TestEngineModeDefault(t *testing.T) {
	pkg := &uci.Package{}
	if plan.EngineMode(pkg) != plan.ModeNative {
		t.Fatalf("nil package should default to native")
	}
}

func TestInlineDomainsStableAcrossRefresh(t *testing.T) {
	local := filepath.Join(t.TempDir(), "domains.txt")
	config := `
config section 'main'
	option connection_type 'proxy'
	option proxy_string 'socks5://proxy.example:1080'
	option user_domain_list_type 'text'
	option user_domains_text 'section.example'
	list local_domain_lists '` + local + `'
config user_list 'video'
	option section 'main'
	option domains_text 'googlevideo.com'
config list_route 'video_first'
	option section 'main'
	list lists 'user:video'
	option channel 'balance'
`
	compile := func(raw, localDomain string) string {
		t.Helper()
		if err := os.WriteFile(local, []byte(localDomain+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		pkg, err := uci.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		p, err := plan.CompilePlan(pkg)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.RuleSets) != 3 || len(p.Routes) != 2 || p.Routes[0].Binding != "video_first" {
			t.Fatalf("unexpected rules: %+v %+v", p.RuleSets, p.Routes)
		}
		for _, rs := range p.RuleSets {
			if len(rs.Domains) == 0 || rs.FileStamp != "" || rs.Path != "" {
				t.Fatalf("expected inline domains only: %+v", rs)
			}
		}
		return plan.Hash(p)
	}
	want := compile(config, "local.example")
	if want == "" || compile(config, "local.example") != want {
		t.Fatal("identical domains must not trigger a restart")
	}
	if compile(config, "other.example") == want ||
		compile(strings.Replace(config, "googlevideo.com", "youtube.com", 1), "local.example") == want ||
		compile(strings.Replace(config, "section.example", "new.example", 1), "local.example") == want {
		t.Fatal("changed domains must update the plan")
	}
}

func TestFullRouteSectionsHaveStableOrder(t *testing.T) {
	pkg, err := uci.Parse(`
config section 'b'
	option connection_type 'proxy'
	option proxy_string 'socks5://b.example:1080'
config section 'a'
	option connection_type 'proxy'
	option proxy_string 'socks5://a.example:1080'
config client_rule 'first'
	option mode 'full_route'
	option section 'b'
	option ip '192.168.1.2'
config client_rule 'second'
	option mode 'full_route'
	option section 'a'
	option ip '192.168.1.3'
`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		p, err := plan.CompilePlan(pkg)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Routes) < 2 || p.Routes[0].Section != "a" || p.Routes[1].Section != "b" || len(p.Routes[0].SourceIPCIDR) == 0 {
			t.Fatalf("unstable client routes: %+v", p.Routes)
		}
	}
}

func TestURLTestLogLevel(t *testing.T) {
	const config = `config section 'main'
 option connection_type 'proxy'
 option proxy_config_type 'urltest'
 list urltest_proxy_links 'socks5://127.0.0.1:1080'
config section 'vpn'
 option connection_type 'vpn'
 option interface 'tun0'
 option failover_vpn_enabled '1'
 list failover_proxy_links 'socks5://127.0.0.1:1081'
 option urltest_log_level 'off'
`
	hashes := map[string]string{}
	for _, level := range []string{"", "info", "error", "off", "invalid"} {
		pkg, err := uci.Parse(config)
		if err != nil {
			t.Fatal(err)
		}
		if level != "" {
			pkg.Section("main").Options["urltest_log_level"] = level
		}
		p, err := plan.CompilePlan(pkg)
		if level == "invalid" {
			if err == nil || !strings.Contains(err.Error(), "urltest_log_level") {
				t.Fatalf("invalid level: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, ob := range p.Outbounds {
			if ob.URLTest != nil {
				got[ob.Tag] = ob.URLTest.LogLevel
			}
		}
		want := level
		if want == "" {
			want = "info"
		}
		if got[plan.URLTestTag("main")] != want || got[plan.URLTestTag("vpn")] != "off" {
			t.Fatalf("level %q: %v", level, got)
		}
		hashes[level] = plan.Hash(p)
	}
	if hashes[""] != hashes["info"] || hashes["info"] == hashes["error"] || hashes["info"] == hashes["off"] {
		t.Fatalf("unexpected plan hashes: %v", hashes)
	}
}

func TestIdlePlan(t *testing.T) {
	for _, threshold := range []string{"", "0", "50", "-1", "1.5", "1000001"} {
		pkg, err := uci.Parse("config section 'main'\n option connection_type 'proxy'\n option proxy_config_type 'urltest'\n list urltest_proxy_links 'socks5://127.0.0.1:1080'\n")
		if err != nil {
			t.Fatal(err)
		}
		pkg.Section("main").Options["urltest_idle_threshold_kbps"] = threshold
		p, err := plan.CompilePlan(pkg)
		if threshold != "" && threshold != "0" && threshold != "50" {
			if err == nil || !strings.Contains(err.Error(), "urltest_idle_threshold_kbps") {
				t.Fatalf("accepted %q: %v", threshold, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var ut *plan.URLTestPlan
		for _, ob := range p.Outbounds {
			if ob.Tag == plan.URLTestTag("main") {
				ut = ob.URLTest
			}
		}
		if ut == nil || (threshold == "50" && (ut.IdleThresholdKBps != 50 || ut.Idle != "5m")) || (threshold != "50" && ut.IdleThresholdKBps != 0) {
			t.Fatalf("%q: %+v", threshold, ut)
		}
	}
}
