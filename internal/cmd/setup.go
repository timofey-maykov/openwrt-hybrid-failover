package cmd

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/diag"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/dnsmasq"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lanipv6"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/netlink"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
	"github.com/tmaykov/openwrt-hybrid-failover/openwrt"
)

const setupDir = "/var/run/hybrid-failover/setup"
const setupBackup = "/etc/hybrid-failover/setup-restore.json"
const setupLife = 15 * time.Minute

type setupRequest struct {
	setupInput
	Action string
	Job    string
}

func setupError(code string) map[string]any { return map[string]any{"error": code} }

func setupRevision(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func isFactory(raw []byte) bool {
	p, e := uci.Parse(string(raw))
	ref, _ := uci.Parse(openwrt.DefaultConfig)
	return e == nil && reflect.DeepEqual(p, ref)
}

func writePrivate(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".setup-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func saveSetup(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writePrivate(path, data)
}

func loadSetup(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func setupID() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(id[:])
}

func validSetupID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 32 && err == nil
}

func setupInfo() map[string]any {
	raw, err := os.ReadFile(paths.UCIConfig)
	if err != nil {
		return setupError("config")
	}
	var backup setupSnapshot
	canUndo := loadSetup(setupBackup, &backup) == nil && backup.After == setupRevision(raw) && !bytes.Equal(backup.Config, raw)
	return map[string]any{"factory": isFactory(raw), "interfaces": setupInterfaces(), "restore": canUndo}
}

// Long probes and service startup run outside rpcd. Never pass a URL through
// argv, LuCI storage or a response. Only one short-lived preview per router.
func runSetup(args []string) int {
	if len(args) == 1 && args[0] == "worker" {
		return setupWorker()
	}
	if len(args) == 1 && args[0] == "info" {
		printJSON(setupInfo())
		return 0
	}
	var req setupRequest
	if len(args) != 0 || json.NewDecoder(io.LimitReader(os.Stdin, 65536)).Decode(&req) != nil {
		printJSON(setupError("input"))
		return 1
	}
	printJSON(dispatchSetup(req))
	return 0
}

func dispatchSetup(req setupRequest) map[string]any {
	if err := os.MkdirAll(setupDir, 0700); err != nil {
		return setupError("storage")
	}
	if req.Action == "status" {
		var result map[string]any
		if !validSetupID(req.Job) || loadSetup(setupDir+"/"+req.Job, &result) != nil {
			return setupError("expired")
		}
		return result
	}
	if req.Action != "preview" && req.Action != "apply" && req.Action != "undo" && req.Action != "discard" {
		return setupError("input")
	}
	// Pass the open lock to the child so another tab cannot race a restart.
	lock, err := os.Open(setupDir)
	if err != nil {
		return setupError("storage")
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return setupError("busy")
	}
	files, _ := os.ReadDir(setupDir)
	for _, f := range files {
		if st, e := f.Info(); e == nil && time.Since(st.ModTime()) > setupLife {
			_ = os.Remove(filepath.Join(setupDir, f.Name()))
		}
	}
	if req.Action == "discard" {
		var preview setupPreview
		path := setupDir + "/preview"
		if validSetupID(req.Preview) && loadSetup(path, &preview) == nil && preview.ID == req.Preview {
			_ = os.Remove(path)
		}
		return map[string]any{"discarded": true}
	}
	req.Job = setupID()
	waiting := map[string]any{"job": req.Job, "busy": true}
	if req.Job == "" || saveSetup(setupDir+"/"+req.Job, waiting) != nil {
		return setupError("storage")
	}
	data, err := json.Marshal(req)
	if err != nil {
		return setupError("input")
	}
	self, err := os.Executable()
	if err != nil {
		return setupError("config")
	}
	cmd := exec.Command(self, "setup", "worker")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.ExtraFiles = []*os.File{lock}
	// An unlinked file keeps the payload private even if the parent exits
	// before the worker starts reading.
	f, err := os.CreateTemp(setupDir, "request-")
	if err != nil {
		return setupError("storage")
	}
	defer f.Close()
	if os.Remove(f.Name()) != nil {
		return setupError("storage")
	}
	if _, err = f.Write(data); err != nil {
		return setupError("storage")
	}
	if _, err = f.Seek(0, 0); err != nil {
		return setupError("storage")
	}
	cmd.Stdin = f
	if cmd.Start() != nil {
		return setupError("config")
	}
	_ = cmd.Process.Release()
	return waiting
}

func setupWorker() int {
	var req setupRequest
	if json.NewDecoder(os.Stdin).Decode(&req) != nil || !validSetupID(req.Job) {
		return 1
	}
	// Close the inherited lock when this process exits, not on init restart.
	syscall.CloseOnExec(3)
	result := doSetup(req)
	if saveSetup(setupDir+"/"+req.Job, result) != nil {
		return 1
	}
	return 0
}

func setupChecks() string {
	for _, tool := range []string{"uci", "nft", "ip", "crontab", paths.CoreInit, "/etc/init.d/dnsmasq"} {
		if _, err := exec.LookPath(tool); err != nil {
			return "packages"
		}
	}
	if exec.Command("nft", "list", "tables").Run() != nil {
		return "packages"
	}
	for _, mod := range []string{"nft_tproxy", "nft_socket"} {
		if _, err := os.Stat("/sys/module/" + mod); err != nil {
			if exec.Command("modprobe", mod).Run() != nil {
				return "packages"
			}
		}
	}
	return ""
}

func doSetup(req setupRequest) map[string]any {
	if req.Action == "undo" {
		return undoSetup()
	}
	if code := setupChecks(); code != "" {
		return setupError(code)
	}
	raw, err := os.ReadFile(paths.UCIConfig)
	if err != nil {
		return setupError("config")
	}
	var p setupPreview
	file := setupDir + "/preview"
	switch req.Action {
	case "preview":
		_ = os.Remove(file)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
		defer cancel()
		p, code := setupSource(ctx, req.setupInput)
		if code != "" {
			return setupError(code)
		}
		p.ID = setupID()
		p.Revision = setupRevision(raw)
		p.Created = time.Now()
		result := prepareSetup(ctx, &p)
		if result["error"] != nil {
			return result
		}
		if p.ID == "" || saveSetup(file, p) != nil {
			return setupError("storage")
		}
		result["factory"] = isFactory(raw)
		return result
	case "apply":
		if loadSetup(file, &p) != nil || !validSetupID(req.Preview) || p.ID != req.Preview || time.Since(p.Created) > setupLife {
			return setupError("expired")
		}
		if p.Revision != setupRevision(raw) || (!isFactory(raw) && !req.Replace) {
			return setupError("changed")
		}
		if p.Interface != "" && !slices.Contains(setupInterfaces(), p.Interface) {
			return setupError("interface")
		}
		next, owned, err := setupConfig(p, req.setupInput)
		if err != nil {
			return setupError("selection")
		}
		pkg, err := uci.Parse(string(next))
		if err != nil {
			return setupError("selection")
		}
		pl, err := plan.CompilePlan(pkg)
		if err != nil || plan.ValidatePlan(pl) != nil || len(pl.Routes) == 0 || len(pl.Sections) == 0 || !pl.Sections[0].ListBased {
			return setupError("selection")
		}
		result := installSetup(raw, next, owned, p, pl)
		if result["error"] == nil {
			_ = os.Remove(file)
		}
		return result
	}
	return setupError("input")
}

type setupSnapshot struct {
	Config, Owned, Status []byte
	Running, Enabled      bool
	After                 string
}

func captureSetup(raw []byte) (setupSnapshot, error) {
	b := setupSnapshot{Config: raw, Running: exec.Command(paths.CoreInit, "running").Run() == nil || engine.Alive(), Enabled: exec.Command(paths.CoreInit, "enabled").Run() == nil}
	for path, value := range map[string]*[]byte{paths.SubscriptionState: &b.Owned, paths.SubscriptionStatus: &b.Status} {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return b, err
		}
		*value = data
	}
	return b, nil
}

func replaceSetup(old []byte, b setupSnapshot) error {
	return uci.WithConfigLock(func() error {
		data, err := os.ReadFile(paths.UCIConfig)
		if err != nil || !bytes.Equal(old, data) || uci.CheckPending(paths.UCIPackage) != nil {
			return errors.New("changed")
		}
		for path, value := range map[string][]byte{paths.SubscriptionState: b.Owned, paths.SubscriptionStatus: b.Status} {
			if value == nil {
				err = os.Remove(path)
				if os.IsNotExist(err) {
					err = nil
				}
			} else {
				err = writePrivate(path, value)
			}
			if err != nil {
				return err
			}
		}
		return writePrivate(paths.UCIConfig, b.Config)
	})
}

func setupInit(action string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, paths.CoreInit, action)
	cmd.Env = append(os.Environ(), "HF_START_RETRIES=1")
	return cmd.Run()
}

func setupReady(manual bool) bool {
	deadline := time.Now().Add(28 * time.Second)
	for time.Now().Before(deadline) {
		if engine.Alive() && netlink.Check() == nil && (manual || dnsmasq.LANForwardingOK()) {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}

func restoreSetup(old []byte, b setupSnapshot) error {
	// A previous manually managed DNS configuration makes the stop
	// hook skip cleanup. Restore the wizard's LAN changes in that case.
	cfg, err := uci.Parse(string(b.Config))
	if err != nil {
		return err
	}
	manual := cfg.Section("settings").GetBool("dont_touch_dhcp", false)
	if err := replaceSetup(old, b); err != nil {
		return err
	}
	if manual {
		if err := setupInit("stop"); err != nil {
			return err
		}
		if err := errors.Join(dnsmasq.Restore(), lanipv6.Restore()); err != nil {
			return err
		}
	}
	action := "disable"
	if b.Enabled {
		action = "enable"
	}
	if err := setupInit(action); err != nil {
		return err
	}
	if !b.Running {
		return setupInit("stop")
	}
	if err := setupInit("restart"); err != nil {
		return err
	}
	if cfg.ServiceEnabled() && !setupReady(manual) {
		return errors.New("restore")
	}
	return nil
}

func setupPending() bool {
	for _, name := range []string{paths.UCIPackage, "dhcp", "network"} {
		if uci.CheckPending(name) != nil {
			return true
		}
	}
	_, err := os.Stat(filepath.Join(paths.PendingDir, "pending.json"))
	return !os.IsNotExist(err)
}

func installSetup(raw, next, owned []byte, p setupPreview, pl *plan.Plan) map[string]any {
	if setupPending() {
		return setupError("pending")
	}
	backup, err := captureSetup(raw)
	if err != nil {
		return setupError("storage")
	}
	backup.After = setupRevision(next)
	if saveSetup(setupBackup, backup) != nil {
		return setupError("storage")
	}
	if err := replaceSetup(raw, setupSnapshot{Config: next, Owned: owned}); err != nil {
		if err.Error() == "changed" {
			return setupError("changed")
		}
		if replaceSetup(raw, backup) != nil {
			return setupError("restore")
		}
		return setupError("storage")
	}
	ok := setupInit("enable") == nil && setupInit("restart") == nil && setupReady(false) && diag.CheckFakeIP() == nil
	if ok {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		times, _, _ := setupProbe(ctx, pl, true)
		cancel()
		ok = len(times) > 0
	}
	if ok && p.URL != "" {
		cron, e := exec.Command("crontab", "-l").Output()
		ok = e == nil && strings.Contains(string(cron), "hybrid-failover subscription-refresh")
		if ok {
			ok = subscription.WriteStatus(subscription.Status{UpdatedAt: time.Now(), OK: true, Sources: p.Result.Sources, Applied: len(p.Result.Links)}) == nil
		}
	}
	if !ok {
		if restoreSetup(next, backup) != nil {
			return setupError("restore")
		}
		_ = os.Remove(setupBackup)
		return setupError("rolled_back")
	}
	return map[string]any{"applied": true}
}

func undoSetup() map[string]any {
	var b setupSnapshot
	raw, err := os.ReadFile(paths.UCIConfig)
	if err != nil || loadSetup(setupBackup, &b) != nil || b.After != setupRevision(raw) || len(b.Config) == 0 {
		return setupError("changed")
	}
	if setupPending() {
		return setupError("pending")
	}
	if err := restoreSetup(raw, b); err != nil {
		return setupError("restore")
	}
	_ = os.Remove(setupBackup)
	_ = os.Remove(setupDir + "/preview")
	return map[string]any{"restored": true}
}
