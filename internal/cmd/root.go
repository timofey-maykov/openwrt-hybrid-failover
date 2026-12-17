package cmd

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/clash"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/diag"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/dnsmasq"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/ipc"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lanipv6"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lifecycle"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/listroutes"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lists"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/migrate"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/netlink"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/notify"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/pending"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/secrets"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/validation"
)

func Run(args []string) int {
	if len(args) == 0 {
		printUsage()
		return 2
	}
	switch args[0] {
	case "setup":
		return runSetup(args[1:])
	case "migrate":
		return runMigrate(args[1:])
	case "validate":
		return runValidate(args[1:])
	case "apply":
		return runApply(args[1:])
	case "start":
		return runStart(args[1:])
	case "stop":
		return runStop(args[1:])
	case "reload":
		return runReload(args[1:])
	case "restart":
		if runStop(nil) != 0 {
			return 1
		}
		return runStart(nil)
	case "status":
		return runStatus(args[1:])
	case "health":
		return runHealth(args[1:])
	case "rpc":
		return runRPC(args[1:])
	case "pending":
		return runPending(args[1:])
	case "check", "check-nft":
		return runCheckNFT(args[1:])
	case "check-proxy":
		return runCheckProxy(args[1:])
	case "check-fakeip":
		return runCheckFakeIP(args[1:])
	case "global-check":
		return runGlobalCheck(args[1:])
	case "list-update":
		return runListUpdate(args[1:])
	case "subscription-refresh":
		return runSubscriptionRefresh(args[1:])
	case "monitor":
		return runMonitor(args[1:])
	case "update":
		return runUpdate(args[1:])
	case "help", "-h", "--help":
		printUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", args[0])
		printUsage()
		return 2
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `hybrid-failover: Hybrid Failover Core

Usage:
  hybrid-failover migrate [--dry-run]
  hybrid-failover validate [--dry-run]
  hybrid-failover apply [--dry-run]
  hybrid-failover start|stop|reload|restart|status|health|monitor
  hybrid-failover rpc <method> [json args]
  hybrid-failover pending capture|validate|apply|rollback
  hybrid-failover check-nft|check-proxy|check-fakeip|global-check
  hybrid-failover list-update|subscription-refresh
  hybrid-failover update check|apply|status [--tag vX.Y.Z] [--force]

`)
}

func runMigrate(args []string) int {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	dryRun := fs.Bool("dry-run", false, "")
	_ = fs.Parse(args)
	changed, err := migrate.Run(paths.UCIConfig, *dryRun)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if changed {
		fmt.Println("migration applied")
	} else {
		fmt.Println("migration: no changes")
	}
	return 0
}

func runValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	dryRun := fs.Bool("dry-run", false, "")
	uciPath := fs.String("uci", paths.UCIConfig, "")
	engineMode := fs.String("engine", "", "force engine mode: native|singbox")
	_ = fs.Parse(args)

	pkg, err := uci.Load(*uciPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(pkg.SectionNames("section")) == 0 {
		fmt.Fprintln(os.Stderr, "no routing section")
		return 1
	}
	for _, name := range pkg.SectionNames("section") {
		sec := pkg.Section(name)
		if _, err := validation.URLTestFailureThreshold(sec.Get("urltest_failure_threshold", "")); err != nil {
			fmt.Fprintln(os.Stderr, name+":", err)
			return 1
		}
		if _, err := validation.URLTestIdleThreshold(sec.Get("urltest_idle_threshold_kbps", "")); err != nil {
			fmt.Fprintln(os.Stderr, name+":", err)
			return 1
		}
		ci := sec.Get("urltest_check_interval", "")
		idle := sec.Get("urltest_idle_timeout", "")
		if err := validation.ValidateURLTestDurationPair(ci, idle); err != nil {
			fmt.Fprintln(os.Stderr, name+":", err)
			return 1
		}
		for _, link := range append(sec.GetList("failover_proxy_links"), sec.GetList("urltest_proxy_links")...) {
			if err := validation.ValidateProxyURI(link); err != nil {
				fmt.Fprintln(os.Stderr, name+":", err)
				return 1
			}
		}
	}
	if errs := listroutes.Validate(pkg); len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		return 1
	}
	useNative := true
	if *engineMode == "singbox" {
		fmt.Fprintln(os.Stderr, "validate: engine_mode=singbox removed; use --engine native")
		return 1
	}
	if *engineMode == "native" {
		useNative = true
	} else if engine.NativeEnabled(pkg) {
		useNative = true
	} else {
		fmt.Fprintln(os.Stderr, "engine_mode=singbox removed; run hybrid-failover migrate")
		return 1
	}
	if useNative {
		p, err := engine.CompilePlan(pkg)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := engine.ValidatePlan(p); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if *dryRun {
			_, err = lifecycle.Apply(lifecycle.Options{UCIPath: *uciPath, DryRun: true})
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
	}
	fmt.Println("validate: ok")
	return 0
}

func runApply(args []string) int {
	fs := flag.NewFlagSet("apply", flag.ExitOnError)
	dryRun := fs.Bool("dry-run", false, "")
	uciPath := fs.String("uci", paths.UCIConfig, "")
	_ = fs.Parse(args)
	var res lifecycle.Result
	var err error
	if *dryRun {
		res, err = lifecycle.Apply(lifecycle.Options{UCIPath: *uciPath, DryRun: true})
	} else {
		res, err = lifecycle.ApplyAndReloadIfChanged(lifecycle.Options{UCIPath: *uciPath})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if res.Disabled {
		fmt.Println("disabled")
		return 0
	}
	if !*dryRun {
		if err := lifecycle.RequestRoutingRefresh(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	fmt.Printf("apply: hash=%s changed=%v\n", res.ConfigHash, res.Changed)
	return 0
}

func runStart(args []string) int {
	_ = args
	res, err := lifecycle.StartPipeline(lifecycle.StartOptions{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if res.Disabled {
		fmt.Println("disabled")
		return 0
	}
	fmt.Printf("prepared (config hash %s)\n", res.ConfigHash)
	return 0
}

func runStop(args []string) int {
	_ = args
	lifecycle.CancelBackground()
	_ = netlink.Teardown()
	lists.RemoveCron()
	subscription.RemoveCron()
	lists.ClearPID()
	var dnsErr, lanErr error
	if lifecycle.ManageDHCP(paths.UCIConfig) {
		dnsErr = dnsmasq.Restore()
		lanErr = lanipv6.Restore()
	}
	lifecycle.StopNativeEngine()
	if dnsErr != nil {
		fmt.Fprintln(os.Stderr, "restore dnsmasq:", dnsErr)
	}
	if lanErr != nil {
		fmt.Fprintln(os.Stderr, "restore lan ipv6:", lanErr)
	}
	if dnsErr != nil || lanErr != nil {
		return 1
	}
	fmt.Println("stopped")
	return 0
}

func runReload(args []string) int {
	_ = args
	res, err := lifecycle.ApplyAndReloadIfChanged(lifecycle.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if res.Disabled {
		fmt.Println("disabled")
		return 0
	}
	if err := lifecycle.RequestRoutingRefresh(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("reloaded changed=%v\n", res.Changed)
	return 0
}

func runMonitor(args []string) int {
	_ = args
	fmt.Println("hybrid-failover monitor: policy controller + watchdog")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	defer lifecycle.CancelBackground()

	// Only this process owns the engine. Keep watching committed UCI while
	// disabled so a LuCI apply (including an automatic rollback) can wake it.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var monitor serviceMonitor
	for {
		if err := monitor.reconcile(paths.UCIConfig, resumeService, disableService); err != nil {
			fmt.Fprintln(os.Stderr, "hybrid-failover monitor:", err)
		}
		select {
		case <-ctx.Done():
			return 0
		case <-tick.C:
		}
	}
}

type serviceMonitor struct {
	previous    os.FileInfo
	initialized bool
	running     bool
}

func (m *serviceMonitor) reconcile(path string, start func(bool) error, stop func() error) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	prev := m.previous
	if prev != nil && os.SameFile(prev, info) && prev.ModTime() == info.ModTime() && prev.Size() == info.Size() {
		return nil
	}
	pkg, err := uci.Load(path)
	if err != nil {
		return err
	}
	enabled := pkg.ServiceEnabled()
	if prev == nil || m.running != enabled {
		if enabled {
			err = start(!m.initialized)
		} else {
			err = stop()
		}
		// Retry failed transitions. A new commit may also reverse the
		// requested state while a previous shutdown is being cleaned up.
		if err != nil {
			m.previous = nil
			m.initialized = true
			return err
		}
		m.running = enabled
		m.initialized = true
	}
	m.previous = info
	return nil
}

func resumeService(initial bool) error {
	// procd has already prepared the initial startup.
	if !initial {
		res, err := lifecycle.StartPipeline(lifecycle.StartOptions{})
		if err != nil {
			return err
		}
		if res.Disabled {
			return fmt.Errorf("disabled during startup")
		}
	}
	return lifecycle.StartBackground(paths.UCIConfig)
}

func disableService() error {
	rc := runStop(nil)
	_ = os.Remove(paths.FailoverStateFile)
	_ = os.Remove(paths.EngineRuntimeFile)
	_ = os.Remove(paths.SwitchRequestFile)
	if rc != 0 {
		return fmt.Errorf("cleanup incomplete")
	}
	return netlink.CheckStopped()
}

func runStatus(args []string) int {
	_ = args
	report := buildStatusReport(false)
	data, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(data))
	return 0
}

func runHealth(args []string) int {
	_ = args
	report := buildStatusReport(true)
	data, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(data))
	return 0
}

func statusContext() (clashURL, mainSection string, sec *uci.Section) {
	pkg, _ := uci.Load(paths.UCIConfig)
	return statusContextFor(pkg)
}

func statusContextFor(pkg *uci.Package) (clashURL, mainSection string, sec *uci.Section) {
	mainSection = paths.DefaultMainSection
	clashURL = "http://" + clash.DetectListenAddress("")
	if pkg != nil {
		if settings := pkg.Section("settings"); settings != nil {
			clashURL = clash.ResolveBaseURL(settings)
			if ms := settings.Get("main_section", ""); ms != "" {
				mainSection = ms
			}
		}
		sec = pkg.Section(mainSection)
	}
	return clashURL, mainSection, sec
}

func runRPC(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: hybrid-failover rpc <method> [json]")
		return 2
	}
	method := args[0]
	rest := args[1:]
	switch method {
	case "Validate", "validate":
		return runValidate(nil)
	case "Apply", "apply":
		return runApply(nil)
	case "Status", "status":
		return runRPCSectionStatus(false, rest)
	case "Health", "health":
		return runRPCSectionStatus(true, rest)
	case "PendingValidate", "pending_validate":
		return runPending([]string{"validate"})
	case "PendingApply", "pending_apply":
		return runPending([]string{"apply"})
	case "PendingRollback", "pending_rollback":
		return runPending([]string{"rollback"})
	case "CapturePending", "pending_capture":
		return runPending([]string{"capture"})
	case "History", "history":
		events, err := notify.ReadHistory(50)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		enc, _ := json.MarshalIndent(events, "", "  ")
		fmt.Println(string(enc))
		return 0
	case "UpdateCheck", "update_check":
		return runUpdate([]string{"check"})
	case "UpdateApply", "update_apply":
		return runUpdate([]string{"apply"})
	case "UpdateStatus", "update_status":
		return runUpdate([]string{"status"})
	case "CheckNft", "check_nft":
		return runRPCCheckNFT()
	case "CheckFakeip", "check_fakeip":
		return runRPCCheckFakeIP()
	case "GlobalCheck", "global_check":
		return runRPCGlobalCheck()
	case "DecodeURI", "decode_uri":
		return runRPCDecodeURI(rest)
	case "SetChannelExcluded", "set_channel_excluded":
		return runRPCSetChannelExcluded(rest)
	case "SwitchProxy", "switch_proxy":
		return runRPCSwitchProxy(rest)
	case "ExportHistory", "export_history":
		return runRPCExportHistory(rest)
	case "BackupUCI", "backup_uci":
		return runRPCBackupUCI()
	case "RestoreUCI", "restore_uci":
		return runRPCRestoreUCI(rest)
	case "DuplicateSection", "duplicate_section":
		return runRPCDuplicateSection(rest)
	case "ListClients", "list_clients":
		return runRPCListClients()
	case "DelayHistory", "delay_history":
		return runRPCDelayHistory()
	case "ListUpdate", "list_update":
		return runRPCListUpdateRPC()
	case "SubscriptionRefresh", "subscription_refresh":
		return runRPCSubscriptionRefreshRPC()
	case "BackupDownload", "backup_download":
		return runRPCBackupDownload()
	case "Metrics", "metrics":
		return runRPCMetrics()
	case "ExplainRoute", "explain_route":
		if len(rest) < 1 {
			return rpcErr("missing domain")
		}
		var source string
		if len(rest) > 2 {
			source = rest[2]
		}
		out, err := ipc.Explain(rest[0], len(rest) >= 2 && rest[1] == "watch", source)
		if err != nil {
			return rpcErr(err.Error())
		}
		emitJSON(out)
		return 0
	case "ListRoutes", "list_routes":
		return runRPCListRoutes()
	case "SubscriptionStatus", "subscription_status":
		return runRPCSubscriptionStatus()
	default:
		fmt.Fprintf(os.Stderr, "unknown rpc method %q\n", method)
		return 2
	}
}

func runPending(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: pending capture|validate|apply|rollback")
		return 2
	}
	store := pending.NewStore("")
	switch args[0] {
	case "capture":
		if err := pending.CaptureFromUCIChanges(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("pending: captured")
	case "validate":
		if err := store.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("pending: ok")
	case "apply":
		if err := store.ApplyViaUCI(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("pending: applied")
	case "rollback":
		if err := store.Rollback(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("pending: rolled back")
	default:
		return 2
	}
	return 0
}

func runCheckNFT(args []string) int {
	_ = args
	if err := netlink.Check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("nft: ok")
	return 0
}

func runCheckProxy(args []string) int {
	url := "https://www.gstatic.com/generate_204"
	if len(args) > 0 {
		url = args[0]
	}
	if err := diag.CheckProxy(url); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("proxy check: ok")
	return 0
}

func runCheckFakeIP(args []string) int {
	_ = args
	if err := diag.CheckFakeIP(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("fakeip check: ok")
	return 0
}

func runGlobalCheck(args []string) int {
	_ = args
	return runStatus(nil)
}

func runListUpdate(args []string) int {
	_ = args
	u := lists.NewFromUCI(paths.UCIConfig)
	update, err := u.UpdateOnce()
	if err != nil {
		if update.Changed && engine.Alive() {
			if syncErr := lifecycle.RequestEngineSync(); syncErr != nil {
				fmt.Fprintln(os.Stderr, syncErr)
				return 1
			}
		}
		if u.HasValidCache() {
			fmt.Printf("list-update: ok changed=%v (cached)\n", update.Changed)
			return 0
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !update.Changed {
		if engine.Alive() && u.HasValidCache() {
			_ = lifecycle.RequestEngineSync()
		}
		fmt.Println("list-update: ok changed=false")
		return 0
	}
	if engine.Alive() {
		if err := lifecycle.RequestEngineSync(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("list-update: ok changed=true (monitor refresh)")
		return 0
	}
	res, err := lifecycle.ApplyAndReloadIfChanged(lifecycle.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if res.Disabled {
		fmt.Println("disabled")
		return 0
	}
	if err := lifecycle.RequestRoutingRefresh(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("list-update: ok changed=%v\n", res.Changed)
	return 0
}

func runSubscriptionRefresh(args []string) int {
	fs := flag.NewFlagSet("subscription-refresh", flag.ExitOnError)
	dryRun := fs.Bool("dry-run", false, "")
	check := fs.Bool("amnezia-check", false, "")
	merge := fs.Bool("merge", true, "")
	uciPath := fs.String("uci", paths.UCIConfig, "")
	section := fs.String("section", paths.DefaultMainSection, "")
	_ = fs.Parse(args)
	if *uciPath == paths.UCIConfig && !*dryRun {
		lock, e := lockRefresh()
		if e != nil {
			fmt.Fprintln(os.Stderr, "subscription refresh busy")
			return 1
		}
		defer lock.Close()
	}
	pkg, err := uci.Load(*uciPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, secrets.MaskSecrets(err.Error()))
		return 1
	}
	settings := pkg.Section("settings")
	if settings == nil {
		fmt.Fprintln(os.Stderr, "no settings section")
		return 1
	}
	mainSection := *section
	if override := settings.Get("main_section", ""); override != "" {
		mainSection = override
	}
	urls := subscription.NormalizeURLs(settings.GetList("subscription_urls"))
	if *check {
		if *dryRun || *uciPath != paths.UCIConfig {
			return 1
		}
		return checkAmnezia()
	}
	if len(urls) == 0 {
		fmt.Println("subscription: no urls configured")
		return 0
	}
	if !*dryRun {
		if err := subscription.ValidateTarget(pkg.Section(mainSection)); err != nil {
			_ = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), Error: err.Error()})
			fmt.Fprintln(os.Stderr, secrets.MaskSecrets(err.Error()))
			return 1
		}
	}
	f := subscription.NewFetcher()
	f.Identity, err = subscription.IdentityFromSettings(settings)
	if err != nil {
		if !*dryRun {
			_ = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), Error: secrets.MaskSecrets(err.Error())})
		}
		fmt.Fprintln(os.Stderr, secrets.MaskSecrets(err.Error()))
		return 1
	}
	if *dryRun {
		for _, raw := range urls {
			if strings.HasPrefix(raw, "vpn://") {
				fmt.Fprintln(os.Stderr, "Amnezia profile issuance is disabled in dry-run mode")
				return 1
			}
		}
	}
	res, err := f.Fetch(urls)
	if err != nil {
		if !*dryRun {
			_ = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), Error: secrets.MaskSecrets(err.Error()), Sources: res.Sources})
		}
		fmt.Fprintln(os.Stderr, secrets.MaskSecrets(err.Error()))
		return 1
	}
	links, excluded := subscription.FilterLinks(res.Links, settings.GetList("subscription_exclude_keywords"))
	fmt.Printf("subscription: fetched %d links, excluded %d, kept %d for section %q\n", len(res.Links), excluded, len(links), mainSection)
	if len(links) == 0 && excluded > 0 {
		err := "all subscription servers were excluded by keywords; existing channels were kept"
		if !*dryRun {
			_ = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), Error: err, Sources: res.Sources, Excluded: excluded})
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if *dryRun {
		fmt.Println("subscription: dry-run, UCI not modified")
		return 0
	}
	var listKey string
	apply := func() error {
		var err error
		listKey, err = subscription.ApplyLinks(*uciPath, mainSection, links, *merge)
		return err
	}
	if *uciPath == paths.UCIConfig {
		err = uci.WithConfigLock(apply)
	} else {
		err = apply()
	}
	if err != nil {
		_ = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), Error: secrets.MaskSecrets(err.Error()), Sources: res.Sources})
		fmt.Fprintln(os.Stderr, secrets.MaskSecrets(err.Error()))
		return 1
	}
	fmt.Printf("subscription: wrote %d links to %s.%s\n", len(links), mainSection, listKey)
	if applied, err := lifecycle.ApplyAndReloadIfChanged(lifecycle.Options{UCIPath: *uciPath}); err != nil {
		_ = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), Error: secrets.MaskSecrets(err.Error()), Sources: res.Sources})
		fmt.Fprintln(os.Stderr, secrets.MaskSecrets(err.Error()))
		return 1
	} else {
		fmt.Printf("subscription: applied changed=%v\n", applied.Changed)
	}
	_ = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), OK: true, Sources: res.Sources, Applied: len(links), Excluded: excluded})
	return 0
}
