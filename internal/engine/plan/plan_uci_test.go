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
