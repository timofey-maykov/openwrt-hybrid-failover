package plan

import (
	"net/url"
	"reflect"
	"slices"
)

// VLESSRotations accepts only port changes on otherwise identical endpoints.
// A binding that no longer resolves, a reordered channel, or a changed rule
// must go through the normal full plan reload.
func VLESSRotations(old, next *Plan) []OutboundPlan {
	if old == nil || next == nil || len(old.Outbounds) != len(next.Outbounds) || len(old.Channels) != len(next.Channels) {
		return nil
	}
	normalized := *next
	normalized.Outbounds = slices.Clone(next.Outbounds)
	normalized.Channels = slices.Clone(next.Channels)
	var changes []OutboundPlan
	rotated := make(map[string]bool)
	for i, ob := range next.Outbounds {
		prev := old.Outbounds[i]
		if ob.ProxyURI == prev.ProxyURI {
			continue
		}
		if ob.Kind != OutboundVLESS || !onlyPortChanged(prev.ProxyURI, ob.ProxyURI) {
			return nil
		}
		normalized.Outbounds[i].ProxyURI = prev.ProxyURI
		changes = append(changes, ob)
		rotated[ob.Tag] = true
	}
	if len(changes) == 0 {
		return nil
	}
	for i, ch := range next.Channels {
		if rotated[ch.Tag] {
			// Channel IDs include the server port.
			normalized.Channels[i].ID = old.Channels[i].ID
		}
	}
	if !reflect.DeepEqual(old, &normalized) {
		return nil
	}
	return changes
}

func onlyPortChanged(before, after string) bool {
	a, err := url.Parse(before)
	if err != nil || a.Scheme != "vless" || a.Port() == "" {
		return false
	}
	b, err := url.Parse(after)
	if err != nil || b.Hostname() != a.Hostname() || b.Port() == "" || b.Port() == a.Port() {
		return false
	}
	b.Host = a.Host
	return a.String() == b.String()
}
