package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/delayhistory"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lifecycle"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func failedRecently(rows []delayhistory.ChannelHistory, tag string, now, after time.Time) bool {
	for _, row := range rows {
		if row.Channel != tag || len(row.Samples) < 3 {
			continue
		}
		samples := row.Samples[len(row.Samples)-3:]
		for _, s := range samples {
			if s.OK || !s.Time.After(after) || s.Time.After(now) || now.Sub(s.Time) > 10*time.Minute {
				return false
			}
		}
		return !samples[2].Held && now.Sub(samples[2].Time) < 2*time.Minute
	}
	return false
}

func checkAmnezia() int {
	pkg, e := uci.Load(paths.UCIConfig)
	if e != nil {
		return 1
	}
	settings := pkg.Section("settings")
	if settings == nil || !settings.GetBool("enabled", true) || !settings.GetBool("amnezia_failover", true) || setupPending() {
		return 0
	}
	section := settings.Get("main_section", paths.DefaultMainSection)
	sec := pkg.Section(section)
	if sec == nil || !sec.GetBool("enabled", true) || subscription.ValidateTarget(sec) != nil {
		return 0
	}
	urls := settings.GetList("subscription_urls")
	if subscription.CheckAmneziaKeys(urls) != nil {
		return 1
	}
	links := sec.GetList("urltest_proxy_links")
	if sec.Get("connection_type", "") == "vpn" {
		links = sec.GetList("failover_proxy_links")
	}
	rows, err := delayhistory.ReadAll()
	if err != nil || len(rows) == 0 || !engine.Alive() {
		return 0
	}
	compiled, err := plan.CompilePlan(pkg)
	if err != nil {
		return 1
	}
	origins := subscription.LinkSources(section, links)
	for i, link := range links {
		src := origins[i+1]
		if len(src) != 1 || channels.Exclusions(sec)[channels.ID(link)] {
			continue
		}
		n := src[0].Number - 1
		if n < 0 || n >= len(urls) || !strings.HasPrefix(urls[n], "vpn://") || !strings.HasPrefix(src[0].Title, "Amnezia ") {
			continue
		}
		id, _ := amnezia.KeyID(urls[n])
		marker := fmt.Sprintf("/var/run/hybrid-failover/amnezia-%x", id[:12])
		var last time.Time
		if st, err := os.Stat(marker); err == nil {
			last = st.ModTime()
			if last.After(time.Now()) {
				last = time.Time{}
			}
			if time.Since(last) < 10*time.Minute {
				continue
			}
		}
		tag := plan.PeerTag(section, i+1)
		if !failedRecently(rows, tag, time.Now(), last) {
			continue
		}
		for _, ob := range compiled.Outbounds {
			if ob.Tag != tag {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
			defer cancel()
			if _, _, reason := setupProbe(ctx, &plan.Plan{Outbounds: []plan.OutboundPlan{ob}}, true); reason == "" || reason == "proxy_config" {
				continue
			}
			// The account request also verifies that the gateway is reachable before issuance.
			if err := os.WriteFile(marker, []byte("attempt"), 0600); err != nil {
				return 1
			}
			err := subscription.RotateAmnezia(ctx, pkg, section, i, n, func() error {
				_, err := lifecycle.ApplyAndReloadIfChanged(lifecycle.Options{UCIPath: paths.UCIConfig})
				return err
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, "Amnezia rotation failed:", err)
				return 1
			}
			fmt.Println("Amnezia country changed")
			return 0
		}
	}
	return 0
}

func lockRefresh() (*os.File, error) {
	f, e := os.OpenFile("/var/run/hybrid-failover-refresh.lock", os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
