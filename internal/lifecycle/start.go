package lifecycle

import (
	"fmt"
	"log"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lanipv6"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lists"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/netlink"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

type StartOptions struct {
	UCIPath string
}

type StartResult struct {
	ConfigHash string
}

// StartPipeline runs the full Hybrid Failover startup sequence.
func StartPipeline(opts StartOptions) (StartResult, error) {
	if opts.UCIPath == "" {
		opts.UCIPath = paths.UCIConfig
	}

	pkg, err := uci.Load(opts.UCIPath)
	if err != nil {
		return StartResult{}, fmt.Errorf("load uci: %w", err)
	}

	// A failed cold start must not redirect LAN traffic to a dead listener.
	// Keep a running monitor's rules intact on a repeated start.
	started := false
	defer func() {
		if !started && !engine.Alive() {
			_ = netlink.Teardown()
		}
	}()

	// nft first: LAN keeps tproxy even if plan compile / AWG2 is slow.
	if err := netlink.ApplyFromUCI(pkg); err != nil {
		return StartResult{}, fmt.Errorf("nft setup: %w", err)
	}

	applyOpts := Options{
		UCIPath: opts.UCIPath,
	}
	res, err := Apply(applyOpts)
	if err != nil {
		return StartResult{}, err
	}
	if err := lanipv6.ApplyFromUCI(opts.UCIPath); err != nil {
		return StartResult{}, fmt.Errorf("lan ipv6: %w", err)
	}
	started = true

	_ = lists.InstallCron(opts.UCIPath)
	if err := subscription.InstallCron(opts.UCIPath); err != nil {
		log.Printf("hybrid-failover start: subscription cron: %v", err)
	}

	updater := lists.NewFromUCI(opts.UCIPath)
	// procd starts the monitor after this command exits. Its watchdog
	// fetches missing lists once the download proxy is ready.
	if updater.ViaProxy && !engine.Alive() {
		return StartResult{ConfigHash: res.ConfigHash}, nil
	}
	go func() {
		// Cold boot / empty stubs: download lists, then force monitor to reload
		// ruleset files (plan hash alone often stays the same).
		if _, listErr := updater.UpdateOnce(); listErr != nil {
			log.Printf("hybrid-failover start: list update: %v", listErr)
			if updater.HasValidCache() {
				_ = RequestEngineSync()
			}
			return
		}
		if err := RefreshListsWithMonitor(opts.UCIPath); err != nil {
			log.Printf("hybrid-failover start: refresh after list update: %v", err)
			_ = RequestEngineSync()
		}
	}()

	return StartResult{ConfigHash: res.ConfigHash}, nil
}
