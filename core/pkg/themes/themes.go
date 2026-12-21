// Package themes keeps the custom themes the apps sync between paired
// devices (themes.json in the state directory). The core treats a theme's
// definition as opaque JSON: the apps validate it and build its stylesheet
// themselves, so nothing a device receives reaches CSS unchecked.
package themes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Limits on what a device accepts from another.
const (
	MaxThemes = 200
	MaxSize   = 8 << 10 // one theme's definition
)

var (
	validID = regexp.MustCompile(`^custom-[a-z0-9]{1,40}$`)
	lookID  = regexp.MustCompile(`^[a-z0-9-]{1,60}$`) // a built-in look or a custom one
)

// Theme is one custom theme, or a tombstone once deleted.
type Theme struct {
	Data    json.RawMessage `json:"data,omitempty"` // the app's definition (absent when deleted)
	Updated int64           `json:"updated"`        // unix milliseconds of the last edit
	Deleted bool            `json:"deleted,omitempty"`
}

// Active is the theme choice, synced only where both devices opt in.
type Active struct {
	ID      string `json:"id"`
	Updated int64  `json:"updated"`
}

// Doc is what devices exchange and the store keeps.
type Doc struct {
	Themes map[string]Theme `json:"themes"`
	Active *Active          `json:"active,omitempty"`
}

// Settings are this device's opt-ins.
type Settings struct {
	Sync       bool `json:"sync"`        // sync custom themes with paired devices
	SyncActive bool `json:"sync_active"` // also the theme choice
}

type file struct {
	Settings
	Doc
}

// Store is themes.json.
type Store struct {
	path string
	mu   sync.Mutex
}

func Open(stateDir string) *Store { return &Store{path: filepath.Join(stateDir, "themes.json")} }

func (s *Store) load() (file, error) {
	f := file{Doc: Doc{Themes: map[string]Theme{}}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, err
	}
	if f.Themes == nil {
		f.Themes = map[string]Theme{}
	}
	return f, nil
}

func (s *Store) save(f file) error {
	b, _ := json.Marshal(f)
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Get returns the settings and themes.
func (s *Store) Get() (Settings, Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	return f.Settings, f.Doc, err
}

// SetSettings changes the opt-ins.
func (s *Store) SetSettings(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return err
	}
	f.Settings = v
	return s.save(f)
}

// Valid checks a theme from anywhere: a custom-… ID, a JSON object of
// bounded size, or a tombstone.
func Valid(id string, t Theme) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("theme id %q: must be custom-<a-z0-9>", id)
	}
	if t.Deleted {
		return nil
	}
	if len(t.Data) > MaxSize {
		return fmt.Errorf("theme %s: definition larger than %d bytes", id, MaxSize)
	}
	var obj map[string]any
	if json.Unmarshal(t.Data, &obj) != nil {
		return fmt.Errorf("theme %s: definition is not a JSON object", id)
	}
	return nil
}

// Put records this device's edit (a tombstone when deleted).
func (s *Store) Put(id string, data json.RawMessage, deleted bool) (Theme, error) {
	t := Theme{Data: data, Updated: time.Now().UnixMilli(), Deleted: deleted}
	if deleted {
		t.Data = nil
	}
	if err := Valid(id, t); err != nil {
		return t, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return t, err
	}
	if old, ok := f.Themes[id]; ok && old.Updated >= t.Updated {
		t.Updated = old.Updated + 1 // a clock behind the last edit still counts as newer
	}
	if _, ok := f.Themes[id]; !ok && len(f.Themes) >= MaxThemes {
		return t, fmt.Errorf("at most %d themes", MaxThemes)
	}
	f.Themes[id] = t
	return t, s.save(f)
}

// SetActive records this device's theme choice.
func (s *Store) SetActive(id string) error {
	if !lookID.MatchString(id) {
		return fmt.Errorf("theme id %q is not a look", id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return err
	}
	a := &Active{ID: id, Updated: time.Now().UnixMilli()}
	if f.Active != nil && f.Active.Updated >= a.Updated {
		a.Updated = f.Active.Updated + 1
	}
	f.Active = a
	return s.save(f)
}

// newer: the later edit; a tie goes the same way on both devices.
func newer(a, b Theme) bool {
	if a.Updated != b.Updated {
		return a.Updated > b.Updated
	}
	if a.Deleted != b.Deleted {
		return a.Deleted
	}
	return bytes.Compare(a.Data, b.Data) > 0
}

// Merge folds another device's doc into this one (each theme: the newer
// edit wins; deletions are tombstones, so they win over older edits) and
// returns the result and whether anything here changed. Invalid themes
// from the other side are skipped. withActive merges the theme choice too.
func (s *Store) Merge(in Doc, withActive bool) (Doc, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return Doc{}, false, err
	}
	changed := false
	for id, t := range in.Themes {
		if Valid(id, t) != nil {
			continue
		}
		old, ok := f.Themes[id]
		if (!ok && len(f.Themes) >= MaxThemes) || (ok && !newer(t, old)) {
			continue
		}
		f.Themes[id] = t
		changed = true
	}
	if withActive && in.Active != nil && lookID.MatchString(in.Active.ID) {
		if f.Active == nil || in.Active.Updated > f.Active.Updated {
			f.Active = in.Active
			changed = true
		}
	}
	if changed {
		if err := s.save(f); err != nil {
			return Doc{}, false, err
		}
	}
	out := f.Doc
	if !withActive {
		out.Active = nil
	}
	return out, changed, nil
}
