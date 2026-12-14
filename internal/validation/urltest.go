package validation

import (
	"fmt"
	"strconv"
	"strings"
)

// ValidateURLTestDurationPair checks sing-box rule: check_interval <= idle_timeout.
// Either value may be empty (skipped).
func ValidateURLTestDurationPair(checkInterval, idleTimeout string) error {
	checkInterval = strings.TrimSpace(checkInterval)
	idleTimeout = strings.TrimSpace(idleTimeout)
	if checkInterval == "" || idleTimeout == "" {
		return nil
	}
	intervalSec, err := SingboxDurationSeconds(checkInterval)
	if err != nil {
		return fmt.Errorf("urltest_check_interval: %w", err)
	}
	idleSec, err := SingboxDurationSeconds(idleTimeout)
	if err != nil {
		return fmt.Errorf("urltest_idle_timeout: %w", err)
	}
	if intervalSec > idleSec {
		return fmt.Errorf(
			"urltest_check_interval (%s) не может быть больше urltest_idle_timeout (%s): для sing-box нужно interval ≤ idle_timeout (например interval 30s, idle 5m)",
			checkInterval, idleTimeout,
		)
	}
	return nil
}

// SingboxDurationSeconds parses sing-box durations like 30s, 5m, 1h.
func SingboxDurationSeconds(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("пустая длительность")
	}
	if len(s) < 2 {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("некорректная длительность %q", s)
		}
		return n, nil
	}
	if len(s) >= 3 && strings.EqualFold(s[len(s)-2:], "ms") {
		numStr := strings.TrimSpace(s[:len(s)-2])
		n, err := strconv.Atoi(numStr)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("некорректная длительность %q", s)
		}
		return n / 1000, nil
	}
	unit := s[len(s)-1]
	numStr := strings.TrimSpace(s[:len(s)-1])
	n, err := strconv.Atoi(numStr)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("некорректная длительность %q", s)
	}
	switch unit {
	case 's', 'S':
		return n, nil
	case 'm', 'M':
		return n * 60, nil
	case 'h', 'H':
		return n * 3600, nil
	case 'd', 'D':
		return n * 86400, nil
	default:
		return 0, fmt.Errorf("неизвестная единица в %q (используйте s, m, h)", s)
	}
}

func urltestPeerOption(option string) string {
	switch option {
	case "urltest_check_interval", "urltest_interval":
		return "urltest_idle_timeout"
	case "urltest_idle_timeout":
		return "urltest_check_interval"
	default:
		return ""
	}
}

func UCIOptionName(key string) string {
	if i := strings.LastIndex(key, "."); i >= 0 {
		return key[i+1:]
	}
	return key
}

func UCIPeerKey(key, peerOption string) string {
	if peerOption == "" {
		return ""
	}
	if i := strings.LastIndex(key, "."); i >= 0 {
		return key[:i+1] + peerOption
	}
	return ""
}

// PeerURLTestUCIKey returns the paired urltest option key, or "" if not a urltest duration key.
func PeerURLTestUCIKey(key string) string {
	return UCIPeerKey(key, urltestPeerOption(UCIOptionName(key)))
}

// ValidateURLTestUCISet validates sing-box urltest timing after setting key to newValue.
// peerValue is the current UCI value of the paired option (may be empty).
func ValidateURLTestUCISet(key, newValue, peerValue string) error {
	if UCIOptionName(key) == "urltest_idle_threshold_kbps" {
		_, err := URLTestIdleThreshold(newValue)
		return err
	}
	opt := UCIOptionName(key)
	if urltestPeerOption(opt) == "" {
		return nil
	}
	var checkInterval, idleTimeout string
	switch opt {
	case "urltest_check_interval", "urltest_interval":
		checkInterval = newValue
		idleTimeout = peerValue
	case "urltest_idle_timeout":
		idleTimeout = newValue
		checkInterval = peerValue
	default:
		return nil
	}
	return ValidateURLTestDurationPair(checkInterval, idleTimeout)
}

// URLTestIdleThreshold is in decimal kilobytes per second. Zero keeps
// background checks enabled, including for older configurations.
func URLTestIdleThreshold(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n > 1000000 {
		return 0, fmt.Errorf("urltest_idle_threshold_kbps must be an integer between 0 and 1000000")
	}
	return int(n), nil
}

// URLTestFailureThreshold preserves one-round failure detection on upgrade.
func URLTestFailureThreshold(raw string) (int, error) {
	if raw == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 10 {
		return 0, fmt.Errorf("urltest_failure_threshold must be 1..10")
	}
	return n, nil
}
