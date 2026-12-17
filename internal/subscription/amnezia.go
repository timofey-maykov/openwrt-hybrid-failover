package subscription

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

// Check all sources before any request can replace an existing device profile.
func CheckAmneziaKeys(urls []string) error {
	seen := map[[32]byte]bool{}
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, "vpn://") {
			continue
		}
		id, err := amnezia.KeyID(raw)
		if err != nil {
			return err
		}
		if seen[id] {
			return amnezia.APIError("amnezia_duplicate")
		}
		seen[id] = true
	}
	return nil
}

// Rotate only the managed channel. Other subscriptions, manual entries and
// their positions must survive even if their providers are currently offline.
func RotateAmnezia(ctx context.Context, pkg *uci.Package, section string, index, source int, reload func() error) error {
	settings, sec := pkg.Section("settings"), pkg.Section(section)
	key, err := listKeyForSection(sec)
	if err != nil {
		return err
	}
	urls := settings.GetList("subscription_urls")
	links := sec.GetList(key)
	st := loadOwnedState(section)
	invalid := errors.New("Amnezia source changed")
	if !slices.Equal(urls, NormalizeURLs(urls)) || CheckAmneziaKeys(urls) != nil || index < 0 || index >= len(links) || source < 0 || source >= len(urls) || len(st.Origins) != len(st.Links) {
		return invalid
	}
	pos := -1
	for i, link := range st.Links {
		if link == links[index] && len(st.Origins[i]) == 1 && st.Origins[i][0].Number == source+1 {
			pos = i
			break
		}
	}
	if pos < 0 {
		return invalid
	}
	// Source numbers can change when an administrator reorders subscriptions.
	// Require the current device key to match the managed profile as well.
	if !amnezia.OwnsProfile(urls[source], links[index]) {
		return invalid
	}
	next, err := amnezia.NextSubscription(ctx, urls[source], urls...)
	if err != nil {
		return err
	}
	r, err := NewFetcher().FetchContext(ctx, []string{next})
	if err != nil {
		return err
	}
	if len(r.Links) != 1 {
		return invalid
	}
	l := r.Links[0]
	if channels.Exclusions(sec)[channels.ID(l.URI)] {
		return errors.New("replacement channel excluded")
	}
	oldID := channels.ID(links[index]) + "="
	names := sec.GetList("channel_names")
	for i, name := range names {
		if !strings.HasPrefix(name, oldID) {
			continue
		}
		replacement := channels.ID(l.URI) + "=" + strings.TrimPrefix(name, oldID)
		for j, n := range st.Names {
			if n == name {
				replacement = channels.ID(l.URI) + "=" + l.Name
				st.Names[j] = replacement
			}
		}
		names[i] = replacement
	}
	urls[source] = next
	links[index] = l.URI
	st.Links[pos] = l.URI
	st.Origins[pos][0].Title = r.Sources[0].Title
	var changes uci.Changes
	changes.Set(paths.UCIPackage, settings, "subscription_urls", uci.Value{List: urls})
	changes.Set(paths.UCIPackage, sec, key, uci.Value{List: links})
	changes.Set(paths.UCIPackage, sec, "channel_names", uci.Value{List: names})
	// Never overwrite edits made while the remote gateway was responding.
	current, loadErr := uci.Load(paths.UCIConfig)
	if loadErr != nil || !reflect.DeepEqual(current.Section("settings"), settings) || !reflect.DeepEqual(current.Section(section), sec) {
		return invalid
	}
	if err := changes.Apply(reload); err != nil {
		return errors.New("cannot apply Amnezia profile")
	}
	saveOwnedState(st)
	if status, ok := ReadStatus(); ok && len(status.Sources) == len(urls) {
		status.Sources[source] = r.Sources[0]
		_ = storeStatus(status)
	}
	return nil
}
