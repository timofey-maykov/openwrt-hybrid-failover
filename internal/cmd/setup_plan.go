package cmd

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/ipc"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
	"github.com/tmaykov/openwrt-hybrid-failover/openwrt"
)

type setupInput struct {
	Link      string
	Interface string
	Preview   string
	Services  []string
	Domains   []string
	Devices   []string
	Direct    bool
	Replace   bool
}

type setupPreview struct {
	ID, Revision, Interface, URL string
	Created                      time.Time
	Result                       subscription.Result
}

func setupInterfaces() []string {
	var found []string
	cfg, _ := uci.Load("/etc/config/network")
	ifaces, _ := net.Interfaces()
	for _, dev := range ifaces {
		if dev.Flags&net.FlagUp == 0 || dev.Flags&net.FlagLoopback != 0 || strings.HasPrefix(dev.Name, "pawg") {
			continue
		}
		proto := cfg.Section(dev.Name).Get("proto", "")
		if proto == "wireguard" || proto == "amneziawg" || proto == "openvpn" || (dev.Flags&net.FlagPointToPoint != 0 && (strings.HasPrefix(dev.Name, "wg") || strings.HasPrefix(dev.Name, "awg") || strings.HasPrefix(dev.Name, "tun"))) {
			found = append(found, dev.Name)
		}
	}
	return found
}

func safeSetupValue(s string) bool { return len(s) <= 16384 && !strings.ContainsAny(s, "'\"\r\n\x00") }

func setupSource(ctx context.Context, in setupInput) (setupPreview, string) {
	var p setupPreview
	link := strings.TrimSpace(in.Link)
	if !safeSetupValue(link) || (link == "") == (in.Interface == "") {
		return p, "link"
	}
	if in.Interface != "" {
		if !slices.Contains(setupInterfaces(), in.Interface) {
			return p, "interface"
		}
		p.Interface = in.Interface
	} else if strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://") {
		p.URL = link
		res, err := subscription.NewFetcher().FetchContext(ctx, []string{link})
		if err != nil {
			if strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "401") {
				return p, "denied"
			}
			if strings.Contains(err.Error(), "supported") || strings.Contains(strings.ToLower(err.Error()), "html") {
				return p, "empty"
			}
			return p, "fetch"
		}
		p.Result = res
	} else if item, ok := subscription.ParseLink(link); ok {
		p.Result.Links = []subscription.Link{item}
	} else {
		return p, "link"
	}
	if len(p.Result.Links) > 256 {
		return p, "limit"
	}
	for i, l := range p.Result.Links {
		if !safeSetupValue(l.URI) {
			return p, "link"
		}
		if !safeSetupValue(l.Name) || strings.Contains(l.Name, "://") {
			p.Result.Links[i].Name = ""
		}
	}
	return p, ""
}

func setupConfig(p setupPreview, in setupInput) ([]byte, []byte, error) {
	var b strings.Builder
	// Only fixed option names and validated single-line values reach UCI.
	settings, _, _ := strings.Cut(openwrt.DefaultConfig, "config section 'glob'")
	if p.URL != "" {
		if !safeSetupValue(p.URL) {
			return nil, nil, fmt.Errorf("url")
		}
		settings = strings.Replace(settings, "option subscription_update_interval 'off'", "option subscription_update_interval '1d'", 1)
		settings = strings.Replace(settings, "list subscription_urls\n", "list subscription_urls '"+p.URL+"'\n", 1)
	}
	// Empty list placeholders from the example configuration render as
	// a blank removable item in LuCI. Omit them from the generated file.
	for _, key := range []string{"subscription_urls", "include_source_ips", "exclude_source_ips", "routing_excluded_ips"} {
		settings = strings.ReplaceAll(settings, "\tlist "+key+"\n", "")
	}
	b.WriteString(settings)
	b.WriteString("\toption setup_completed '1'\n\nconfig section 'glob'\n\toption enabled '1'\n\toption urltest_check_interval '30s'\n\toption urltest_idle_timeout '5m'\n\toption urltest_failure_threshold '2'\n")
	direct := "0"
	if in.Direct {
		direct = "1"
	}
	fmt.Fprintf(&b, "\toption direct_when_down '%s'\n", direct)
	var state []byte
	if p.Interface != "" {
		if !safeSetupValue(p.Interface) {
			return nil, nil, fmt.Errorf("interface")
		}
		fmt.Fprintf(&b, "\toption connection_type 'vpn'\n\toption interface '%s'\n\toption failover_vpn_enabled '0'\n", p.Interface)
	} else {
		b.WriteString("\toption connection_type 'proxy'\n\toption proxy_config_type 'urltest'\n")
		if len(p.Result.Links) == 0 {
			return nil, nil, fmt.Errorf("empty")
		}
		for _, l := range p.Result.Links {
			if !safeSetupValue(l.URI) || !safeSetupValue(l.Name) {
				return nil, nil, fmt.Errorf("link")
			}
			fmt.Fprintf(&b, "\tlist urltest_proxy_links '%s'\n", l.URI)
		}
		names, raw, err := subscription.InitialState("glob", p.Result.Links)
		if err != nil {
			return nil, nil, err
		}
		if p.URL != "" {
			state = raw
		}
		for _, name := range names {
			fmt.Fprintf(&b, "\tlist channel_names '%s'\n", name)
		}
	}
	if len(in.Devices) > 128 || len(in.Services)+len(in.Domains) == 0 || len(in.Domains) > 64 {
		return nil, nil, fmt.Errorf("selection")
	}
	for _, ip := range in.Devices {
		a, err := netip.ParseAddr(ip)
		if err != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsLoopback() {
			return nil, nil, fmt.Errorf("ip")
		}
		fmt.Fprintf(&b, "\tlist list_source_ips '%s'\n", ip)
	}
	seen := map[string]bool{}
	var named strings.Builder
	for _, key := range in.Services {
		svc, ok := plan.SetupServices[key]
		if !ok || seen[key] {
			return nil, nil, fmt.Errorf("service")
		}
		seen[key] = true
		if svc.Community {
			fmt.Fprintf(&b, "\tlist community_lists '%s'\n", key)
			continue
		}
		fmt.Fprintf(&named, "\nconfig user_list 'setup_%s'\n\toption section 'glob'\n\toption title '%s'\n\toption domains_text '%s'\n", key, svc.Title, svc.Domains)
	}
	if len(in.Domains) > 0 {
		b.WriteString("\toption user_domain_list_type 'dynamic'\n")
		for _, d := range in.Domains {
			if !ipc.ValidHost(d) || !strings.Contains(d, ".") {
				return nil, nil, fmt.Errorf("domain")
			}
			fmt.Fprintf(&b, "\tlist user_domains '%s'\n", d)
		}
	}
	b.WriteString(named.String())
	return []byte(b.String()), state, nil
}

// Probe real outbound handlers without starting the live engine or redirects.
// Limit simultaneous handshakes on small routers. AWG needs an interface
// created at apply time and must not be presented as tested before that.
func setupProbe(ctx context.Context, p *plan.Plan, live bool) (map[string]int, int, string) {
	times := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	tickets := make(chan struct{}, 4)
	deferred := 0
	for _, ob := range p.Outbounds {
		if ob.Kind == plan.OutboundAWG2Bind && !live {
			if _, err := exec.LookPath("awg"); err != nil {
				return nil, 0, "awg"
			}
			deferred++
			continue
		}
		if ob.ProxyURI == "" && ob.Kind != plan.OutboundDirectBind && ob.Kind != plan.OutboundAWG2Bind {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		tickets <- struct{}{}
		wg.Add(1)
		go func(o plan.OutboundPlan) {
			defer wg.Done()
			defer func() { <-tickets }()
			c, cancel := context.WithTimeout(ctx, 7*time.Second)
			defer cancel()
			reg, err := outbound.NewRegistry(c, []plan.OutboundPlan{o})
			if err != nil {
				return
			}
			defer reg.Stop()
			h, err := reg.Handler(o.Tag)
			if err != nil {
				return
			}
			if ms, err := outbound.ProbeHTTP(c, h, ""); err == nil {
				mu.Lock()
				times[o.Tag] = ms
				mu.Unlock()
			}
		}(ob)
	}
	wg.Wait()
	if len(times)+deferred == 0 {
		return nil, 0, "offline"
	}
	return times, deferred, ""
}

func prepareSetup(ctx context.Context, p *setupPreview) map[string]any {
	raw, _, err := setupConfig(*p, setupInput{Domains: []string{"setup.example"}})
	if err != nil {
		return setupError("link")
	}
	pkg, err := uci.Parse(string(raw))
	if err != nil {
		return setupError("link")
	}
	compiled, err := plan.CompilePlan(pkg)
	if err != nil {
		return setupError("link")
	}
	delays, later, code := setupProbe(ctx, compiled, false)
	if code != "" {
		return setupError(code)
	}
	total := len(compiled.Channels)
	if p.Interface == "" {
		type peer struct {
			link subscription.Link
			ms   int
		}
		var usable []peer
		for i, l := range p.Result.Links {
			ms := delays[plan.PeerTag("glob", i+1)]
			if ms == 0 && later > 0 && (strings.HasPrefix(l.URI, "awg2://") || strings.HasPrefix(l.URI, "vpn://")) {
				ms = 999999
			}
			if ms > 0 {
				usable = append(usable, peer{l, ms})
			}
		}
		sort.SliceStable(usable, func(i, j int) bool { return usable[i].ms < usable[j].ms })
		p.Result.Links = nil
		for _, v := range usable {
			p.Result.Links = append(p.Result.Links, v.link)
		}
		if len(usable) == 0 {
			return setupError("offline")
		}
	}
	return map[string]any{"preview": p.ID, "available": len(delays), "total": total, "deferred": later, "subscription": p.URL != "", "iface": p.Interface}
}
