package cmd

import (
	"errors"
	"slices"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/lifecycle"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/subscription"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

// Re-read by stable ID under the same lock as subscription refresh.
// An old tab must never exclude the new occupant of a numbered slot.
func channelChange(pkg *uci.Package, section, id string, exclude bool) (uci.Changes, error) {
	sec := pkg.Section(section)
	if sec == nil || sec.Type != "section" || !engine.NativeEnabled(pkg) || subscription.ValidateTarget(sec) != nil {
		return nil, errors.New("invalid_section")
	}
	skip := channels.Exclusions(sec)
	found, alternative := false, false
	for _, ch := range channels.List(sec) {
		if ch.Primary {
			continue
		}
		if ch.ID == id {
			found = true
		} else if !skip[ch.ID] {
			alternative = true
		}
	}
	if !found {
		return nil, errors.New("unknown_channel")
	}
	if skip[id] == exclude {
		return nil, nil
	}
	if exclude && !alternative {
		return nil, errors.New("last_channel")
	}

	const key = "excluded_channels"
	ids := sec.GetList(key)
	if exclude {
		ids = append(ids, id)
	} else {
		ids = slices.DeleteFunc(ids, func(v string) bool { return v == id })
	}
	var changes uci.Changes
	changes.Set(paths.UCIPackage, sec, key, uci.Value{List: ids})
	sec.Lists[key] = ids
	p, err := engine.CompilePlan(pkg)
	if err != nil || engine.ValidatePlan(p) != nil {
		return nil, errors.New("invalid_plan")
	}
	return changes, nil
}

func runRPCSetChannelExcluded(args []string) int {
	if len(args) != 3 || (args[2] != "0" && args[2] != "1") {
		return rpcErr("invalid_request")
	}
	err := uci.WithConfigLock(func() error {
		if uci.CheckPending(paths.UCIPackage) != nil {
			return errors.New("pending_edits")
		}
		pkg, err := uci.Load(paths.UCIConfig)
		if err != nil {
			return errors.New("invalid_plan")
		}
		changes, err := channelChange(pkg, args[0], args[1], args[2] == "1")
		if err != nil {
			return err
		}
		if err = changes.Apply(lifecycle.RequestEngineSync); err != nil {
			return errors.New("save_failed")
		}
		return nil
	})
	if err != nil {
		return rpcErr(err.Error())
	}
	emitJSON(map[string]any{"ok": true})
	return 0
}
