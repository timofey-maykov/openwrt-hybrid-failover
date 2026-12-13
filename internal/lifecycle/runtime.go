package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/dnsmasq"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lanipv6"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

var bgCancel context.CancelFunc

// StartBackground runs native engine (when enabled), failover controller, and watchdog until CancelBackground.
func StartBackground(uciPath string) {
	CancelBackground()
	ctx, cancel := context.WithCancel(context.Background())
	bgCancel = cancel
	initEnginePlanHashFromDisk()
	if uciPath == "" {
		uciPath = paths.UCIConfig
	}
	if pkg, err := uci.Load(uciPath); err == nil && engine.NativeEnabled(pkg) {
		go runNativeEngineSupervisor(ctx, uciPath)
		go runEnginePlanSyncLoop(ctx, uciPath)
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "hybrid-failover engine: uci load: %v\n", err)
	}
	go DefaultFailoverController(uciPath).Run(ctx)
	go DefaultWatchdog(uciPath).Run(ctx)
	go runMemoryScavengeLoop(ctx)
}

// runNativeEngineSupervisor keeps the engine loop alive across panics / unexpected exits.
// Native-disabled (p==nil) is handled inside the loop with a slow poll, not a restart storm.
func runNativeEngineSupervisor(ctx context.Context, uciPath string) {
	for {
		if ctx.Err() != nil {
			return
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					fmt.Fprintf(os.Stderr, "hybrid-failover engine: panic: %v\n%s\n", r, debug.Stack())
				}
			}()
			runNativeEngineLoop(ctx, uciPath)
		}()
		if ctx.Err() != nil {
			return
		}
		fmt.Fprintf(os.Stderr, "hybrid-failover engine: loop exited, restarting in 2s\n")
		if !sleepOrDone(ctx, 2*time.Second) {
			return
		}
	}
}

func runNativeEngineLoop(ctx context.Context, uciPath string) {
	// consecutiveFastFailures counts Run() exits that happen almost
	// immediately (e.g. a listener port still held by a not-yet-released
	// socket). A fixed 2s retry forever turns that into a tight bind-fail
	// spin (observed in production: 24+ minutes, ~2s cadence, never
	// recovering on its own) instead of giving the port time to actually
	// free up. Back off exponentially on fast failures; a Run() that stays
	// up for a while resets it.
	consecutiveFastFailures := 0
	const fastFailThreshold = 3 * time.Second
	const maxBackoff = 30 * time.Second
	// bindFailExitAfter is how many consecutive fast failures on an address
	// already in use we tolerate before letting procd respawn the process.
	const bindFailExitAfter = 8

	for {
		select {
		case <-ctx.Done():
			engine.Default().Stop()
			return
		default:
		}

		p, hash, err := compileEnginePlan(uciPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "hybrid-failover engine: compile plan: %v\n", err)
			if !sleepOrDone(ctx, 5*time.Second) {
				return
			}
			continue
		}
		if p == nil {
			// Native mode off in UCI: keep the supervisor idle instead of exiting.
			if !sleepOrDone(ctx, 30*time.Second) {
				return
			}
			continue
		}

		eng := engine.Default()
		eng.Stop()
		// On a managed-to-manual reload release only a previous HF
		// override, never an independently configured manual forwarder.
		if p.DNS.ListenPort == plan.ManualDNSPort && dnsmasq.LANForwardingOK() {
			if err := dnsmasq.Restore(); err != nil {
				log.Printf("hybrid-failover engine: restore dnsmasq: %v", err)
				if !sleepOrDone(ctx, 5*time.Second) {
					return
				}
				continue
			}
		}
		if err := eng.ApplyPlan(p); err != nil {
			fmt.Fprintf(os.Stderr, "hybrid-failover engine: apply plan: %v\n", err)
			if !sleepOrDone(ctx, 5*time.Second) {
				return
			}
			continue
		}
		NoteEnginePlanHash(hash)
		_ = os.WriteFile(enginePlanHashPath, []byte(hash+"\n"), 0o644)

		cfgCtx, cfgCancel := context.WithCancel(ctx)
		if p.DNS.ListenPort == plan.DNSListenPort {
			go configureDNSMasqWhenReady(cfgCtx, uciPath)
		}
		runStart := time.Now()
		runErr := eng.Run(ctx)
		cfgCancel()
		if runErr != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "hybrid-failover engine: run: %v\n", runErr)
		}
		_ = engine.WriteRuntimeSnapshot(eng.Snapshot())

		if ctx.Err() != nil {
			return
		}

		delay := 2 * time.Second
		if runErr != nil && (time.Since(runStart) < fastFailThreshold || errors.Is(runErr, syscall.EADDRINUSE)) {
			consecutiveFastFailures++
			delay = fastFailBackoff(consecutiveFastFailures, maxBackoff)
			log.Printf("hybrid-failover engine: startup failed (%d in a row), backing off %s", consecutiveFastFailures, delay)
			// DNS retries a bind for five seconds internally, which is longer
			// than fastFailThreshold. Count these failures too.
			if consecutiveFastFailures >= bindFailExitAfter && errors.Is(runErr, syscall.EADDRINUSE) {
				log.Printf("hybrid-failover engine: %d bind failures in a row, exiting for a clean respawn", consecutiveFastFailures)
				os.Exit(1)
			}
		} else {
			consecutiveFastFailures = 0
		}
		// Brief FakeIP gap during restart is OK; do not Restore dnsmasq here
		// (watchdog restores only after sustained DNS outage).
		if !sleepOrDone(ctx, delay) {
			return
		}
	}
}

func shouldManageDNSMasq(uciPath string) bool {
	pkg, err := uci.Load(uciPath)
	if err != nil {
		return true
	}
	settings := pkg.Section("settings")
	return settings == nil || !settings.GetBool("dont_touch_dhcp", false)
}

func configureDNSMasqWhenReady(ctx context.Context, uciPath string) {
	if !shouldManageDNSMasq(uciPath) {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !engine.Default().Ready() || !engine.DNSReady() || ctx.Err() != nil {
				continue
			}
			if err := lanipv6.ApplyFromUCI(uciPath); err != nil {
				fmt.Fprintf(os.Stderr, "hybrid-failover engine: lan ipv6: %v\n", err)
			}
			if ctx.Err() != nil || !shouldManageDNSMasq(uciPath) {
				return
			}
			if err := dnsmasq.Configure(); err != nil {
				fmt.Fprintf(os.Stderr, "hybrid-failover engine: dnsmasq configure: %v\n", err)
				if !sleepOrDone(ctx, 10*time.Second) {
					return
				}
				continue
			}
			return
		}
	}
}

func runEnginePlanSyncLoop(ctx context.Context, uciPath string) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		SyncNativeEnginePlan(ctx, uciPath)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sleepOrDone(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func runMemoryScavengeLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			debug.FreeOSMemory()
		}
	}
}

// CancelBackground stops background controller and watchdog goroutines.
func CancelBackground() {
	if bgCancel != nil {
		bgCancel()
		bgCancel = nil
	}
	stopNativeEngine()
}

func nativeModeFromUCI(uciPath string) bool {
	pkg, err := uci.Load(uciPath)
	if err != nil {
		return plan.LoadEngineMode() == plan.ModeNative
	}
	return engine.NativeEnabled(pkg)
}

// fastFailBackoff doubles the restart delay per consecutive fast failure and
// caps it. The exponent is capped too: shifting by the raw failure count
// overflows after 63 and yields a zero delay, which is how a stuck bind turned
// into a restart every few milliseconds.
func fastFailBackoff(failures int, maxBackoff time.Duration) time.Duration {
	if failures < 1 {
		failures = 1
	}
	exp := failures - 1
	if exp > 5 {
		exp = 5
	}
	delay := 2 * time.Second * time.Duration(1<<uint(exp))
	if delay > maxBackoff {
		delay = maxBackoff
	}
	return delay
}
