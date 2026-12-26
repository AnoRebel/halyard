package updater

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Interval is how often to look for updates. A check is a request to the
// update server that says this device runs Halyard and which version, so
// it is a setting, with a modest default.
type Interval string

const (
	Off    Interval = "off"    // never contact the update server
	Manual Interval = "manual" // only when asked
	Daily  Interval = "daily"
	Weekly Interval = "weekly"
)

func (i Interval) every() (time.Duration, bool) {
	switch i {
	case Daily:
		return 24 * time.Hour, true
	case Weekly:
		return 7 * 24 * time.Hour, true
	}
	return 0, false
}

// Channels.
const (
	Stable = "stable"
	Beta   = "beta"
)

// Settings are what the user chose about updates. Nothing installs by
// itself: Download only fetches and verifies, leaving installing to them.
type Settings struct {
	Every       Interval  `json:"every"`
	Channel     string    `json:"channel"`
	Download    bool      `json:"download"`
	LastChecked time.Time `json:"lastChecked,omitzero"`
	Announced   string    `json:"announced,omitempty"` // the version the user was last told about
}

// Defaults: check daily on the stable channel, download only when asked.
func Defaults() Settings { return Settings{Every: Daily, Channel: Stable} }

// Valid says why settings can't be used: they arrive through the window's
// API, and an unknown value must not quietly mean something else.
func (s Settings) Valid() error {
	switch s.Every {
	case Off, Manual, Daily, Weekly:
	default:
		return fmt.Errorf("%q is not off, manual, daily or weekly", s.Every)
	}
	if s.Channel != Stable && s.Channel != Beta {
		return fmt.Errorf("%q is not the stable or beta channel", s.Channel)
	}
	return nil
}

// Due says whether a background check should run now.
func (s Settings) Due(now time.Time) bool {
	every, ok := s.Every.every()
	return ok && (s.LastChecked.IsZero() || now.Sub(s.LastChecked) >= every)
}

// Store keeps the settings in a file (nothing here is secret).
type Store struct {
	path string
	mu   sync.Mutex
	s    Settings
}

// OpenStore reads saved settings; a missing or unusable file means the
// defaults (losing a preference beats losing the updater).
func OpenStore(path string) *Store {
	st := &Store{path: path, s: Defaults()}
	if b, err := os.ReadFile(path); err == nil {
		var saved Settings
		if json.Unmarshal(b, &saved) == nil && saved.Valid() == nil {
			st.s = saved
		}
	}
	return st
}

// Settings returns the current choice.
func (st *Store) Settings() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s
}

// Save records a change, refusing values it doesn't understand.
// LastChecked and Announced stay this package's to keep.
func (st *Store) Save(s Settings) error {
	if err := s.Valid(); err != nil {
		return err
	}
	st.mu.Lock()
	s.LastChecked, s.Announced = st.s.LastChecked, st.s.Announced
	st.s = s
	st.mu.Unlock()
	return st.write(s)
}

// MarkChecked records a check (a failed write only means checking sooner).
func (st *Store) MarkChecked(t time.Time) { st.mark(func(s *Settings) { s.LastChecked = t }) }

// MarkAnnounced records that the user knows about version.
func (st *Store) MarkAnnounced(version string) {
	st.mark(func(s *Settings) { s.Announced = version })
}

func (st *Store) mark(f func(*Settings)) {
	st.mu.Lock()
	f(&st.s)
	s := st.s
	st.mu.Unlock()
	st.write(s)
}

func (st *Store) write(s Settings) error {
	if err := os.MkdirAll(filepath.Dir(st.path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}
