package lifecycle

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lists"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

type Options struct {
	UCIPath string
	DryRun  bool
}

type Result struct {
	Disabled   bool
	ConfigHash string
	Changed    bool
}

func Apply(opts Options) (Result, error) {
	if opts.UCIPath == "" {
		opts.UCIPath = paths.UCIConfig
	}

	pkg, err := uci.Load(opts.UCIPath)
	if err != nil {
		return Result{}, fmt.Errorf("load uci: %w", err)
	}
	// Turning interception off must work even with an incomplete routing plan.
	if !opts.DryRun && !pkg.ServiceEnabled() {
		return Result{Disabled: true}, nil
	}
	if len(pkg.SectionNames("section")) == 0 {
		return Result{}, fmt.Errorf("no routing section in UCI")
	}

	awg2Synced := false
	if !opts.DryRun {
		var err error
		awg2Synced, err = SetupAWG2FromUCI(pkg)
		if err != nil {
			return Result{}, err
		}
		if awg2Synced {
			if pkg2, err := uci.Load(opts.UCIPath); err == nil {
				pkg = pkg2
			}
		}
	}

	if !engine.NativeEnabled(pkg) {
		return Result{}, fmt.Errorf("engine_mode=singbox removed; run hybrid-failover migrate")
	}
	if opts.DryRun {
		p, err := engine.CompilePlan(pkg)
		if err != nil {
			return Result{}, fmt.Errorf("compile engine plan: %w", err)
		}
		if err := engine.ValidatePlan(p); err != nil {
			return Result{}, err
		}
		hashStr := plan.Hash(p)
		oldHash, _ := os.ReadFile(enginePlanHashPath)
		changed := string(oldHash) != hashStr+"\n" || awg2Synced
		return Result{ConfigHash: hashStr, Changed: changed}, nil
	}
	res, err := applyNativeEngine(opts.UCIPath)
	if err != nil {
		return Result{}, err
	}
	if awg2Synced {
		res.Changed = true
	}
	return res, nil
}

// LuCI reload and the monitor can observe the same enable event. Serialize
// device setup and crontab edits across processes, reading UCI under the lock.
func prepare(opts Options) (res Result, err error) {
	if opts.DryRun {
		return Apply(opts)
	}
	apply := func() error {
		var applyErr error
		res, applyErr = Apply(opts)
		if applyErr == nil && !res.Disabled {
			// Subscription changes do not necessarily change the engine plan.
			syncCron(opts.UCIPath)
		}
		return applyErr
	}
	if opts.UCIPath == "" || opts.UCIPath == paths.UCIConfig {
		err = uci.WithConfigLock(apply)
	} else {
		err = apply()
	}
	return res, err
}

// ApplyAndReloadIfChanged runs Apply and reloads the native engine when the config hash changed.
func ApplyAndReloadIfChanged(opts Options) (Result, error) {
	res, err := prepare(opts)
	if err != nil || res.Disabled || opts.DryRun {
		return res, err
	}
	if !res.Changed {
		return res, nil
	}
	if err := reloadNativeEngine(context.Background(), opts.UCIPath); err != nil {
		return res, err
	}
	return res, nil
}

const routingRequestPath = "/var/run/hybrid-failover/routing.request"

// A CLI process must never install redirects. If the engine is down the
// next successful start will pick up the complete current configuration.
func RequestRoutingRefresh() error {
	if !engine.Alive() {
		return nil
	}
	return os.WriteFile(routingRequestPath, []byte("1\n"), 0o644)
}

func syncCron(uciPath string) {
	if uciPath == "" {
		uciPath = paths.UCIConfig
	}
	_ = lists.InstallCron(uciPath)
	if err := subscription.InstallCron(uciPath); err != nil {
		log.Printf("hybrid-failover apply: subscription cron: %v", err)
	}
}
