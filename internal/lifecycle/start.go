package lifecycle

import (
	"log"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lists"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
)

type StartOptions struct {
	UCIPath string
}

type StartResult struct {
	ConfigHash string
}

// StartPipeline prepares the configuration before procd launches the monitor.
func StartPipeline(opts StartOptions) (StartResult, error) {
	if opts.UCIPath == "" {
		opts.UCIPath = paths.UCIConfig
	}

	// procd starts the monitor after this command exits. Only the monitor
	// can prove its own listeners are ready and take ownership of routing.
	if !engine.Alive() {
		deactivateRouting()
	}
	applyOpts := Options{
		UCIPath: opts.UCIPath,
	}
	res, err := Apply(applyOpts)
	if err != nil {
		return StartResult{}, err
	}
	_ = lists.InstallCron(opts.UCIPath)
	if err := subscription.InstallCron(opts.UCIPath); err != nil {
		log.Printf("hybrid-failover start: subscription cron: %v", err)
	}

	// Only the long-lived watchdog can finish the initial download. It
	// retries missing lists once the download proxy is available.
	return StartResult{ConfigHash: res.ConfigHash}, nil
}
