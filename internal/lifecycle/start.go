package lifecycle

import (
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
)

type StartOptions struct {
	UCIPath string
}

// StartPipeline prepares the configuration before procd launches the monitor.
func StartPipeline(opts StartOptions) (Result, error) {
	if opts.UCIPath == "" {
		opts.UCIPath = paths.UCIConfig
	}

	// procd starts the monitor after this command exits. Only the monitor
	// can prove its own listeners are ready and take ownership of routing.
	if !engine.Alive() {
		deactivateRouting()
	}
	return prepare(Options{UCIPath: opts.UCIPath})
}
