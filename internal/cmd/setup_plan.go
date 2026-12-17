package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/ipc"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/outbound"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
	"github.com/tmaykov/openwrt-hybrid-failover/openwrt"
)

type setupInput struct {
	Source          int
	Revision        string
	Link            string
	AmneziaCount    int
	AmneziaExtra    []string
	AmneziaCountry  string
	AmneziaProtocol string
	Interface       string
	Preview         string
	Services        []string
	Domains         []string
	Devices         []string
	Direct          bool
	Replace         bool
}

type setupPreview struct {
	Measurements                 []amnezia.Measurement
	ExtraURLs                    []string
	ID, Revision, Interface, URL string
	Created                      time.Time
	Result                       subscription.Result
	Account                      *amnezia.Account `json:"-"`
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

func setupFetchError(err error) string {
	var apiErr amnezia.APIError
	if errors.As(err, &apiErr) {
		return string(apiErr)
	}
	var status *subscription.HTTPError
	if errors.As(err, &status) {
		switch status.Code {
		case 401, 403:
			return "denied"
		case 404, 410:
			return "not_found"
		case 429:
			return "rate_limit"
		}
		if status.Code >= 500 {
			return "provider"
		}
		return "fetch"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.HasPrefix(msg, "subscription has no supported links"), strings.HasPrefix(msg, "subscription empty"), strings.HasPrefix(msg, "subscription provider:"):
		return "empty"
	case strings.HasPrefix(msg, "subscription exceeds"):
		return "too_large"
	case strings.HasPrefix(msg, "subscription url must"):
		return "link"
	case strings.Contains(msg, "connection refused"):
		return "refused"
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "server misbehaving"):
		return "lookup"
	case strings.Contains(msg, "x509:"):
		return "certificate"
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline exceeded"):
		return "fetch_timeout"
	}
	return "fetch"
}

func setupSource(ctx context.Context, in setupInput) (setupPreview, string) {
	var p setupPreview
	link := strings.TrimSpace(in.Link)
	if !safeSetupValue(link) || (link == "") == (in.Interface == "") {
		return p, "link"
	}
	if scheme, value, ok := strings.Cut(link, "://"); ok {
		link = strings.ToLower(scheme) + "://" + value
	}
	if strings.HasPrefix(link, "vpn://") {
		if _, err := amnezia.DecodeVPNURI(link); errors.Is(err, amnezia.ErrAPIKey) {
			api, e := amnezia.ParseAccessKey(link)
			if e != nil {
				return p, "amnezia_api"
			}
			_, awgErr := exec.LookPath("awg")
			if in.AmneziaCountry == "" && in.AmneziaProtocol == "" {
				info, e := api.Info(ctx)
				if e != nil {
					return p, setupFetchError(e)
				}
				if awgErr != nil {
					info.Protocol = "vless"
				}
				p.Account = &info
				return p, ""
			}
			if in.AmneziaProtocol == "awg" && awgErr != nil {
				return p, "awg"
			}
			if in.AmneziaCount == 0 {
				in.AmneziaCount = 1
			}
			info, e := api.Info(ctx)
			if e != nil {
				return p, setupFetchError(e)
			}
			urls, selected, e := info.Select(ctx, link, in.AmneziaProtocol, in.AmneziaCount, append([]string{in.AmneziaCountry}, in.AmneziaExtra...), measureTunnel)
			p.Measurements = selected
			if e != nil {
				return p, setupFetchError(e)
			}
			link = urls[0]
			p.ExtraURLs = urls[1:]
			p.URL = link
		}
	}
	if in.Interface != "" {
		if !slices.Contains(setupInterfaces(), in.Interface) {
			return p, "interface"
		}
		p.Interface = in.Interface
	} else if p.URL != "" || strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://") {
		p.URL = link
		res, err := subscription.NewFetcher().FetchContext(ctx, append([]string{link}, p.ExtraURLs...))
		if err != nil {
			return p, setupFetchError(err)
		}
		p.Result = res
	} else if item, ok := subscription.ParseLink(link); ok {
		p.Result.Links = []subscription.Link{item}
	} else if amnezia.IsConfURI(link) || strings.HasPrefix(link, "vpn://") {
		return p, "amnezia"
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
		uri := l.URI
		if strings.HasPrefix(uri, "vpn://") {
			decoded, err := amnezia.DecodeVPNURI(uri)
			if errors.Is(err, amnezia.ErrAPIKey) {
				return setupPreview{}, "amnezia_api"
			}
			if errors.Is(err, amnezia.ErrUnsupportedExport) {
				return p, "unsupported_export"
			}
			if err != nil {
				return p, "amnezia"
			}
			uri = decoded
		}
		if strings.HasPrefix(uri, "awg2://") {
			if _, err := amnezia.ParseAWG2URI(uri); err != nil {
				return p, "amnezia"
			}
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
		var entries strings.Builder
		for _, u := range append([]string{p.URL}, p.ExtraURLs...) {
			if !safeSetupValue(u) {
				return nil, nil, fmt.Errorf("url")
			}
			fmt.Fprintf(&entries, "list subscription_urls '%s'\n", u)
		}
		settings = strings.Replace(settings, "list subscription_urls\n", entries.String(), 1)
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

func setupProbeError(err error) string {
	var dns *net.DNSError
	var netErr net.Error
	switch {
	case errors.As(err, &dns):
		return "lookup"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "probe_timeout"
	case strings.HasPrefix(err.Error(), "TLS:"):
		return "probe_tls"
	case strings.HasPrefix(err.Error(), "HTTP status "):
		return "probe_http"
	}
	return "offline"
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
	// A single explanation is only accurate when all failed probes agree.
	var reason string
	failed := func(code string) {
		mu.Lock()
		defer mu.Unlock()
		if reason == "" {
			reason = code
		} else if reason != code {
			reason = "offline"
		}
	}
	for _, ob := range p.Outbounds {
		if ob.Kind == plan.OutboundAWG2Bind && !live {
			if _, err := exec.LookPath("awg"); err != nil {
				wg.Wait()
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
				failed("proxy_config")
				return
			}
			defer reg.Stop()
			h, err := reg.Handler(o.Tag)
			if err != nil {
				failed("proxy_config")
				return
			}
			if ms, err := outbound.ProbeHTTP(c, h, ""); err == nil {
				mu.Lock()
				times[o.Tag] = ms
				mu.Unlock()
			} else {
				failed(setupProbeError(err))
			}
		}(ob)
	}
	wg.Wait()
	if len(times)+deferred == 0 {
		if ctx.Err() != nil {
			reason = "probe_timeout"
		}
		if reason == "" {
			reason = "offline"
		}
		return nil, 0, reason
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
	// A freshly issued VLESS profile may take a moment to reach the server.
	// Retry the handshake once without issuing another profile.
	if len(delays) < len(p.Result.Links) && strings.HasPrefix(p.URL, "vpn://") && strings.HasSuffix(p.URL, ",vless") && code != "proxy_config" {
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			pending := &plan.Plan{}
			for _, ob := range compiled.Outbounds {
				if ob.Kind == plan.OutboundVLESS && delays[ob.Tag] == 0 {
					pending.Outbounds = append(pending.Outbounds, ob)
				}
			}
			if len(pending.Outbounds) > 0 {
				retry, _, reason := setupProbe(ctx, pending, false)
				if len(delays) == 0 {
					delays, code = retry, reason
				} else {
					for tag, ms := range retry {
						delays[tag] = ms
					}
				}
			}
		}
	}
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
		deferred := make(map[string]bool)
		for _, ob := range compiled.Outbounds {
			if ob.Kind == plan.OutboundAWG2Bind {
				deferred[ob.Tag] = true
			}
		}
		for i, l := range p.Result.Links {
			tag := plan.PeerTag("glob", i+1)
			ms := delays[tag]
			if ms == 0 && deferred[tag] {
				ms = 999999
			}
			if ms > 0 || len(p.ExtraURLs) > 0 {
				if ms == 0 {
					ms = 1000000
				}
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
	return map[string]any{"measured": p.Measurements, "preview": p.ID, "available": len(delays), "total": total, "deferred": later, "subscription": p.URL != "", "iface": p.Interface}
}
