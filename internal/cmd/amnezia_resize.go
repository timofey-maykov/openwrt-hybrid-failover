package cmd

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lifecycle"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func resizeProfiles(req setupRequest, raw []byte) map[string]any {
	lock, e := lockRefresh()
	if e != nil {
		return setupError("busy")
	}
	defer lock.Close()
	pkg, e := uci.Parse(string(raw))
	if e != nil || setupPending() {
		return setupError("pending")
	}
	urls := subscription.ProfileURLs(pkg.Section("settings").GetList("subscription_urls"))
	adding := req.Action == "premium" || req.Action == "append"
	var key, proto string
	var countries []string
	if adding {
		if subscription.ValidateTarget(pkg.Section(pkg.Section("settings").Get("main_section", paths.DefaultMainSection))) != nil {
			return setupError("premium_target")
		}
		key, proto = strings.TrimSpace(req.Link), req.AmneziaProtocol
		if !safeSetupValue(key) || !strings.HasPrefix(key, "vpn://") || strings.Contains(key, "#") {
			return setupError("amnezia_api")
		}
		if _, err := amnezia.ParseAccessKey(key); err != nil {
			return setupError("amnezia_api")
		}
		if !slices.Equal(urls, subscription.NormalizeURLs(urls)) {
			return setupError("changed")
		}
		if err := subscription.CheckAmneziaKeys(append(slices.Clone(urls), key)); err != nil {
			return setupError(setupFetchError(err))
		}
		req.Source = len(urls)
		req.AmneziaExtra = append([]string{req.AmneziaCountry}, req.AmneziaExtra...)
	} else {
		key, proto, countries, e = amnezia.Group(urls, req.Source)
		if e != nil {
			return setupError("changed")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	api, e := amnezia.ParseAccessKey(key)
	if e != nil {
		return setupError("amnezia_api")
	}
	info, e := api.Info(ctx)
	if e != nil {
		return setupError(setupFetchError(e))
	}
	if adding {
		_, missing := exec.LookPath("awg")
		if req.Action == "premium" {
			if missing != nil {
				info.Protocol = "vless"
			}
			return map[string]any{"amnezia": info, "revision": setupRevision(raw)}
		}
		if proto == "awg" && missing != nil {
			return setupError("awg")
		}
		if proto != "awg" && proto != "vless" {
			return setupError("amnezia_country")
		}
	}
	if req.Action == "slots" {
		return map[string]any{"account": info, "countries": countries, "protocol": proto, "revision": setupRevision(raw)}
	}
	n := req.AmneziaCount
	if req.Revision != setupRevision(raw) || n < 1 || n > amnezia.MaxSlots || n == len(countries) {
		return setupError("changed")
	}
	common := min(n, len(countries))
	for i := 1; i <= common; i++ {
		if !slices.Contains(info.Slots, i) {
			return setupError("amnezia_denied")
		}
	}
	desired := urls[req.Source : req.Source+common]
	if n > common {
		desired, _, e = info.Select(ctx, key, proto, n, append(slices.Clone(countries), req.AmneziaExtra...), measureTunnel)
		if e != nil {
			return setupError(setupFetchError(e))
		}
	}
	e = subscription.ResizeAmnezia(ctx, pkg, req.Source, desired, func() error {
		_, err := lifecycle.ApplyAndReloadIfChanged(lifecycle.Options{UCIPath: paths.UCIConfig})
		return err
	})
	if e != nil {
		return setupError(setupFetchError(e))
	}
	if n < len(countries) && pkg.Section("settings").GetBool("enabled", true) {
		setupReady(pkg.Section("settings").GetBool("dont_touch_dhcp", false))
	}
	failed := false
	for _, u := range urls[req.Source+common : req.Source+len(countries)] {
		if amnezia.Release(ctx, u) != nil {
			failed = true
		}
	}
	return map[string]any{"resized": true, "releaseFailed": failed}
}
