package diag

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/clash"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/failover"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/netlink"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/singbox"
)

type Report struct {
	ServiceDisabled bool                `json:"service_disabled,omitempty"`
	Sections        []string            `json:"sections,omitempty"`
	SingboxRunning  bool                `json:"singbox_running"`
	EngineRunning   bool                `json:"engine_running"`
	EngineMode      string              `json:"engine_mode,omitempty"`
	NFTOK           bool                `json:"nft_ok"`
	ClashOK         bool                `json:"clash_ok"`
	ManualDNS       bool                `json:"dont_touch_dhcp,omitempty"`
	FakeIPOK        *bool               `json:"fakeip_ok,omitempty"`
	FakeIPSkipped   bool                `json:"fakeip_skipped,omitempty"`
	ActiveOutbound  string              `json:"active_outbound,omitempty"`
	SectionDisabled bool                `json:"section_disabled,omitempty"`
	Errors          []string            `json:"errors,omitempty"`
	Failover        *FailoverInfo       `json:"failover,omitempty"`
	Channels        []ChannelStatus     `json:"channels,omitempty"`
	Controller      []ControllerSection `json:"controller,omitempty"`
	Meta            MetaInfo            `json:"meta,omitempty"`
	DryRun          []DryRunHint        `json:"dry_run,omitempty"`
}

// ControllerSection is runtime state from the failover policy loop.
type ControllerSection struct {
	Section          string `json:"section"`
	Policy           string `json:"policy"`
	Mode             string `json:"mode"`
	Active           string `json:"active"`
	URLTestMember    string `json:"urltest_member,omitempty"`
	PrimaryOK        bool   `json:"primary_ok"`
	PrimaryDelay     int    `json:"primary_delay_ms,omitempty"`
	FailStreak       int    `json:"fail_streak"`
	RecoverStreak    int    `json:"recover_streak"`
	LastProbeAt      string `json:"last_probe_at,omitempty"`
	LastSwitchReason string `json:"last_switch_reason,omitempty"`
	LastSwitchAt     string `json:"last_switch_at,omitempty"`
	ActiveSince      string `json:"active_since,omitempty"`
	LastError        string `json:"last_error,omitempty"`
}

// DryRunHint describes what the controller would do next (no switch).
type DryRunHint struct {
	Section    string `json:"section"`
	Suggestion string `json:"suggestion"`
}

func GlobalCheck(clashURL, selectorTag string) Report {
	return globalCheck(clashURL, selectorTag, plan.LoadEngineMode())
}

func globalCheck(clashURL, selectorTag, engineMode string) Report {
	r := Report{EngineMode: engineMode}
	native := engineMode == plan.ModeNative
	proxyRunning := false
	if native {
		if engine.Alive() {
			r.EngineRunning = true
			r.SingboxRunning = true
			proxyRunning = true
		} else {
			r.Errors = append(r.Errors, "native engine not running")
		}
	} else {
		r.Errors = append(r.Errors, "engine_mode=singbox removed; run hybrid-failover migrate")
	}
	if err := netlink.Check(); err != nil {
		r.Errors = append(r.Errors, err.Error())
	} else {
		r.NFTOK = true
	}
	if native {
		if states, err := failover.ReadRuntimeState(); err == nil {
			for _, st := range states {
				if (selectorTag == "" || selectorTag == plan.OutboundTag(st.Section)) && st.Active != "" && st.Active != plan.OutboundTag(st.Section) {
					r.ActiveOutbound = st.Active
					break
				}
			}
		}
		r.ClashOK = r.EngineRunning
	} else {
		cli := clash.New(clashURL, 5*time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if resp, err := cli.Proxies(ctx); err != nil {
			r.Errors = append(r.Errors, "clash api: "+err.Error())
		} else {
			r.ClashOK = true
			if selectorTag != "" {
				if p, ok := resp.Proxies[selectorTag]; ok {
					r.ActiveOutbound = p.Now
				}
			}
		}
	}
	if shouldCheckFakeIP(proxyRunning) {
		if err := CheckFakeIP(); err != nil {
			r.Errors = append(r.Errors, "fakeip: "+err.Error())
			ok := false
			r.FakeIPOK = &ok
		} else {
			ok := true
			r.FakeIPOK = &ok
		}
	} else {
		r.FakeIPSkipped = true
	}
	return r
}

func shouldCheckFakeIP(singboxRunning bool) bool {
	if os.Getenv("HF_CHECK_FAKEIP") == "1" {
		return true
	}
	return singboxRunning
}

func CheckProxy(testURL string) error {
	if testURL == "" {
		testURL = "https://www.gstatic.com/generate_204"
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(testURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	return nil
}

// CheckFakeIP queries the engine directly. It does not test LAN DNS forwarding.
func CheckFakeIP() error {
	if err := waitForEngineDNS(fakeipEngineWait); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), fakeipLookupTimeout+fakeipRetryDelay*time.Duration(fakeipRetryAttempts))
	defer cancel()
	addr := plan.DNSAddress()
	result, err := lookupFakeIPWithRetry(ctx, addr, singbox.FAKEIPTestDomain)
	if err != nil {
		return fmt.Errorf("dns @%s: %w", addr, err)
	}
	if err := validateFakeIPResult(result); err != nil {
		return err
	}
	if os.Getenv("HF_CHECK_FAKEIP_ROUTE") != "1" {
		return nil
	}
	resolve := fmt.Sprintf("%s:%d:%s", singbox.FAKEIPTestDomain, singbox.FakeIPTestPort, result)
	checkURL := fmt.Sprintf("https://%s:%d/check", singbox.FAKEIPTestDomain, singbox.FakeIPTestPort)
	curlOut, err := exec.Command("curl", "-m", "5", "-sSf", "--resolve", resolve, checkURL).CombinedOutput()
	if err != nil {
		return fmt.Errorf("curl fakeip check: %w: %s", err, string(curlOut))
	}
	return nil
}

func sectionFromSelectorTag(selectorTag string) string {
	if !strings.HasSuffix(selectorTag, "-out") {
		return ""
	}
	return strings.TrimSuffix(selectorTag, "-out")
}
