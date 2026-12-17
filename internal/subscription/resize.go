package subscription

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/amnezia"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

// ResizeAmnezia preserves existing profiles and never refreshes unrelated feeds.
func ResizeAmnezia(ctx context.Context, pkg *uci.Package, index int, desired []string, reload func() error) error {
	bad := amnezia.APIError("changed")
	settings := pkg.Section("settings")
	section := settings.Get("main_section", paths.DefaultMainSection)
	sec := pkg.Section(section)
	key, e := listKeyForSection(sec)
	if e != nil {
		return bad
	}
	urls := ProfileURLs(settings.GetList("subscription_urls"))
	var old []string
	if index == len(urls) {
		if len(desired) == 0 {
			return bad
		}
		_, _, group, err := amnezia.Group(desired, 0)
		if err != nil || len(group) != len(desired) || ValidateTarget(sec) != nil {
			return bad
		}
	} else {
		_, _, old, e = amnezia.Group(urls, index)
	}
	if e != nil || len(desired) == 0 || !slices.Equal(urls, NormalizeURLs(urls)) {
		return bad
	}
	common := min(len(old), len(desired))
	if !slices.Equal(urls[index:index+common], desired[:common]) {
		return bad
	}
	next := slices.Replace(slices.Clone(urls), index, index+len(old), desired...)
	if CheckAmneziaKeys(next) != nil {
		return bad
	}
	st := loadOwnedState(section)
	st.Section = section
	if len(st.Origins) != len(st.Links) {
		return bad
	}
	links, names := sec.GetList(key), sec.GetList("channel_names")
	delta := len(desired) - len(old)
	if delta == 0 {
		return nil
	}
	status, ok := ReadStatus()
	ok = ok && len(status.Sources) == len(urls)
	// Only remove uniquely managed profiles that belong to the local installation.
	removed := 0
	for i := len(st.Links) - 1; i >= 0; i-- {
		origins := st.Origins[i]
		for j, o := range origins {
			n := o.Number - 1
			if n >= index+len(old) {
				origins[j].Number += delta
				continue
			}
			if n < index+common {
				continue
			}
			uri := st.Links[i]
			if len(origins) != 1 || !slices.Contains(links, uri) || !amnezia.OwnsProfile(urls[n], uri) {
				return bad
			}
			links = slices.DeleteFunc(links, func(s string) bool { return s == uri })
			prefix := channels.ID(uri) + "="
			match := func(s string) bool { return strings.HasPrefix(s, prefix) }
			names = slices.DeleteFunc(names, match)
			st.Names = slices.DeleteFunc(st.Names, match)
			st.Links = slices.Delete(st.Links, i, i+1)
			st.Origins = slices.Delete(st.Origins, i, i+1)
			removed++
		}
	}
	if removed != max(0, -delta) {
		return bad
	}
	var added Result
	if delta > 0 {
		added, e = NewFetcher().FetchContext(ctx, desired[common:])
		if e != nil {
			return e
		}
		if len(added.Links) != delta {
			return bad
		}
		for i, l := range added.Links {
			if slices.Contains(links, l.URI) || len(l.Origins) != 1 {
				return bad
			}
			name := channels.ID(l.URI) + "=" + l.Name
			names = append(names, name)
			st.Names = append(st.Names, name)
			links = append(links, l.URI)
			st.Links = append(st.Links, l.URI)
			l.Origins[0].Number = index + common + i + 1
			st.Origins = append(st.Origins, l.Origins)
		}
	}
	current, e := uci.Load(paths.UCIConfig)
	if e != nil || !reflect.DeepEqual(current.Section("settings"), settings) || !reflect.DeepEqual(current.Section(section), sec) || uci.CheckPending(paths.UCIPackage) != nil {
		return bad
	}
	var changes uci.Changes
	changes.Set(paths.UCIPackage, settings, "subscription_urls", uci.Value{List: next})
	changes.Set(paths.UCIPackage, sec, key, uci.Value{List: links})
	changes.Set(paths.UCIPackage, sec, "channel_names", uci.Value{List: names})
	if changes.Apply(reload) != nil {
		return amnezia.APIError("storage")
	}
	saveOwnedState(st)
	if len(urls) == 0 {
		_ = WriteStatus(Status{UpdatedAt: time.Now(), OK: true, Sources: added.Sources, Applied: len(st.Links)})
	} else if ok {
		status.Sources = slices.Replace(status.Sources, index+common, index+len(old), added.Sources...)
		status.Applied = len(st.Links)
		_ = storeStatus(status)
	}
	return nil
}

// ProfileURLs skips empty UCI placeholders without merging duplicate sources.
func ProfileURLs(urls []string) []string {
	return slices.DeleteFunc(slices.Clone(urls), func(u string) bool { return strings.TrimSpace(u) == "" })
}
