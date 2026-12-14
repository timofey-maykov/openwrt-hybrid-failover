package subscription

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/routesreport"
)

type Origin = routesreport.Source

// Panels may encode non-ASCII titles. Never use the subscription URL as a label.
func profileTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if len(title) >= 7 && strings.EqualFold(title[:7], "base64:") {
		payload := strings.TrimRight(strings.TrimSpace(title[7:]), "=")
		decoded, err := base64.RawStdEncoding.DecodeString(payload)
		if err != nil {
			decoded, err = base64.RawURLEncoding.DecodeString(payload)
		}
		if err != nil || !utf8.Valid(decoded) {
			return ""
		}
		title = string(decoded)
	}
	if strings.Contains(title, "://") {
		return ""
	}
	return channels.ShortName(title)
}

func originsForLinks(owned []string, imported []Link) [][]Origin {
	byURI := make(map[string][]Origin, len(imported))
	for _, link := range imported {
		byURI[link.URI] = link.Origins
	}
	out := make([][]Origin, len(owned))
	for i, uri := range owned {
		out[i] = byURI[uri]
	}
	return out
}

// LinkSources matches exact managed links, even when two transports share a
// channel ID or a user has reordered the list. Only labels leave private state.
func LinkSources(section string, current []string) map[int][]Origin {
	if len(current) == 0 {
		return nil
	}
	st := loadOwnedState(section)
	if len(st.Origins) == 0 || len(st.Origins) != len(st.Links) {
		return nil
	}
	byURI := make(map[string][]Origin, len(st.Links))
	for i, uri := range st.Links {
		byURI[uri] = st.Origins[i]
	}
	out := make(map[int][]Origin)
	for i, uri := range current {
		if sources := byURI[uri]; len(sources) > 0 {
			out[i+1] = sources
		}
	}
	return out
}
