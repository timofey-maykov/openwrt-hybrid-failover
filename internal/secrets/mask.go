// Package secrets hides credentials in text that is about to be shown or
// logged: subscription links carry a personal token, proxy links carry keys.
package secrets

import (
	"regexp"
	"strings"
)

var secretURLRe = regexp.MustCompile(`(?i)\b(?:https?|vless|vmess|trojan|ss|ssr|hy2|hysteria2?|tuic|socks5?|wireguard|awg2|vpn|amneziawg)://[^\s'"<>]+`)

// MaskURL hides what makes a link a credential (user info, path, query) and
// keeps enough to recognise it: scheme, host and the last characters.
func MaskURL(u string) string {
	u = strings.TrimSpace(u)
	i := strings.Index(u, "://")
	if i < 0 {
		return u
	}
	scheme, rest := u[:i+3], u[i+3:]
	// In these schemes the "host" part is the whole encoded config: nothing in
	// it is safe to show.
	switch strings.ToLower(strings.TrimSuffix(scheme, "://")) {
	case "vpn", "amneziawg", "vmess", "ssr":
		return scheme + "•••"
	}
	end := strings.IndexAny(rest, "/?#")
	authority, tail := rest, ""
	if end >= 0 {
		authority, tail = rest[:end], rest[end:]
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = "•••@" + authority[at+1:]
	}
	tail = strings.TrimLeft(tail, "/?#")
	if strings.Contains(tail, "…") {
		return u // already masked: text that passes here twice must not shrink further
	}
	switch {
	case tail == "":
		return scheme + authority
	case len(tail) <= 4:
		return scheme + authority + "/…"
	default:
		return scheme + authority + "/…" + tail[len(tail)-4:]
	}
}

// MaskSecrets masks every proxy or subscription link found in free text.
func MaskSecrets(text string) string {
	return secretURLRe.ReplaceAllStringFunc(text, MaskURL)
}

// botTokenRe matches a Telegram bot token: the numeric bot id, a colon and
// the secret. The Bot API puts it into every request path (/bot<token>/...),
// so net/http quotes it in each error about a failed request.
var botTokenRe = regexp.MustCompile(`\d{5,}:[A-Za-z0-9_-]{30,}`)

// MaskBotToken replaces Telegram bot tokens in text with <token>.
func MaskBotToken(text string) string {
	return botTokenRe.ReplaceAllString(text, "<token>")
}
