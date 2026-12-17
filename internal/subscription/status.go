package subscription

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
)

// Refresh summarizes an attempt without storing provider details.
type Refresh struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Applied int       `json:"applied"`
}

// Status is what the last refresh learned, kept for the bot and LuCI.
// URLs are masked.
type Status struct {
	History     []Refresh  `json:"history,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
	// OK is true only after the channels have been applied successfully.
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Sources  []Source `json:"sources"`
	Applied  int      `json:"applied,omitempty"`
	Excluded int      `json:"excluded,omitempty"`
}

// WriteStatus records the outcome of a refresh.
func WriteStatus(st Status) error {
	if err := os.MkdirAll(filepath.Dir(paths.SubscriptionStatus), 0o755); err != nil {
		return err
	}
	old, _ := ReadStatus()
	st.History = append([]Refresh{{At: st.UpdatedAt, OK: st.OK, Applied: st.Applied}}, old.History...)
	if len(st.History) > 10 {
		st.History = st.History[:10]
	}
	st.LastSuccess = old.LastSuccess
	if old.OK {
		st.LastSuccess = &old.UpdatedAt
	}
	if st.OK {
		st.LastSuccess = &st.UpdatedAt
	}
	return storeStatus(st)
}

func storeStatus(st Status) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := paths.SubscriptionStatus + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, paths.SubscriptionStatus)
}

// ReadStatus returns the recorded outcome; ok is false when there is none yet.
func ReadStatus() (Status, bool) {
	raw, err := os.ReadFile(paths.SubscriptionStatus)
	if err != nil {
		return Status{}, false
	}
	var st Status
	if json.Unmarshal(raw, &st) != nil {
		return Status{}, false
	}
	return st, true
}
