package cmd

import (
	"context"
	"slices"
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
	urls := pkg.Section("settings").GetList("subscription_urls")
	key, proto, countries, e := amnezia.Group(urls, req.Source)
	if e != nil {
		return setupError("changed")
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
