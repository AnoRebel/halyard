// Package grants stores which directories this device lets other devices
// reach (remote directory access), and for how long.
package grants

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Grant lets one device (or whoever redeems a one-shot code) reach Root.
type Grant struct {
	ID      string     `json:"id"`
	Peer    string     `json:"peer,omitempty"` // device ID; empty until a code grant is redeemed
	Code    bool       `json:"code,omitempty"` // made by `halyard share` for a one-shot code
	Root    string     `json:"root"`           // canonical absolute directory
	Write   bool       `json:"write,omitempty"`
	Expires *time.Time `json:"expires,omitempty"`
	Created time.Time  `json:"created"`
	Revoked *time.Time `json:"revoked,omitempty"`
}

// Name is what a remote device sees for the grant: the root's base name.
func (g Grant) Name() string { return filepath.Base(g.Root) }

// State is "active", "expired", "revoked" or "pending" (a code not yet redeemed).
func (g Grant) State(now time.Time) string {
	switch {
	case g.Revoked != nil:
		return "revoked"
	case g.Expires != nil && !now.Before(*g.Expires):
		return "expired"
	case g.Peer == "":
		return "pending"
	}
	return "active"
}

var (
	ErrNotFound = errors.New("grant not found")
	ErrExpired  = errors.New("grant expired")
	ErrRevoked  = errors.New("grant revoked")
	// ErrDenied covers everything a remote device may not learn more about.
	ErrDenied = errors.New("permission denied")
)

// Store is a JSON file of grants (0600). Revoked and expired grants stay
// listed until removed with Prune, so `grant list` can say what happened.
type Store struct {
	mu   sync.Mutex
	path string
	now  func() time.Time
}

// Open returns the store in stateDir.
func Open(stateDir string) *Store {
	return &Store{path: filepath.Join(stateDir, "grants.json"), now: time.Now}
}

func (s *Store) load() ([]Grant, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var gs []Grant
	return gs, json.Unmarshal(b, &gs)
}

func (s *Store) save(gs []Grant) error {
	sort.Slice(gs, func(i, j int) bool { return gs[i].Created.Before(gs[j].Created) })
	b, err := json.MarshalIndent(gs, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// CanonicalRoot resolves dir to the absolute, symlink-free directory a grant
// stores. dir must be absolute (a daemon has no meaningful working folder)
// and an existing directory.
func CanonicalRoot(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("grant root %q is not an absolute path", dir)
	}
	c, err := filepath.EvalSymlinks(filepath.Clean(dir))
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(c)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("grant root %s is not a directory", c)
	}
	return c, nil
}

// Add stores a new grant; g.Root is canonicalized and ID/Created are set.
func (s *Store) Add(g Grant) (Grant, error) {
	root, err := CanonicalRoot(g.Root)
	if err != nil {
		return Grant{}, err
	}
	if g.Peer == "" && !g.Code {
		return Grant{}, errors.New("a grant needs a device (or a one-shot code)")
	}
	var id [6]byte
	rand.Read(id[:])
	g.ID, g.Root, g.Created, g.Revoked = hex.EncodeToString(id[:]), root, s.now().UTC(), nil
	s.mu.Lock()
	defer s.mu.Unlock()
	gs, err := s.load()
	if err != nil {
		return Grant{}, err
	}
	return g, s.save(append(gs, g))
}

// List returns every grant, oldest first.
func (s *Store) List() ([]Grant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Get returns one grant by ID.
func (s *Store) Get(id string) (Grant, error) {
	gs, err := s.List()
	if err != nil {
		return Grant{}, err
	}
	for _, g := range gs {
		if g.ID == id {
			return g, nil
		}
	}
	return Grant{}, ErrNotFound
}

func (s *Store) update(id string, f func(*Grant) error) (Grant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gs, err := s.load()
	if err != nil {
		return Grant{}, err
	}
	for i := range gs {
		if gs[i].ID == id {
			if err := f(&gs[i]); err != nil {
				return Grant{}, err
			}
			return gs[i], s.save(gs)
		}
	}
	return Grant{}, ErrNotFound
}

// Revoke ends a grant now. Operations check the store each time, so a
// session already running is refused from its next operation on.
func (s *Store) Revoke(id string) (Grant, error) {
	return s.update(id, func(g *Grant) error {
		if g.Revoked == nil {
			t := s.now().UTC()
			g.Revoked = &t
		}
		return nil
	})
}

// Edit changes a grant's permission and expiry (nil keeps no expiry).
func (s *Store) Edit(id string, write bool, expires *time.Time) (Grant, error) {
	return s.update(id, func(g *Grant) error {
		if g.Revoked != nil {
			return ErrRevoked
		}
		g.Write, g.Expires = write, expires
		return nil
	})
}

// Bind gives a redeemed code grant its device.
func (s *Store) Bind(id, peer string) (Grant, error) {
	return s.update(id, func(g *Grant) error {
		if !g.Code || g.Peer != "" {
			return errors.New("grant is not an unredeemed code grant")
		}
		g.Peer = peer
		return nil
	})
}

// Remove deletes a grant from the list.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	gs, err := s.load()
	if err != nil {
		return err
	}
	for i := range gs {
		if gs[i].ID == id {
			return s.save(append(gs[:i], gs[i+1:]...))
		}
	}
	return ErrNotFound
}

// For returns the active grants peer may use.
func (s *Store) For(peer string) ([]Grant, error) {
	gs, err := s.List()
	if err != nil {
		return nil, err
	}
	now := s.now()
	var out []Grant
	for _, g := range gs {
		if g.Peer == peer && g.State(now) == "active" {
			out = append(out, g)
		}
	}
	return out, nil
}

// Check returns grant id if peer may use it now (for writing, if write).
// Unknown, other devices' and pending grants are ErrDenied, so a device
// learns nothing about grants that aren't its own.
func (s *Store) Check(peer, id string, write bool) (Grant, error) {
	g, err := s.Get(id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Grant{}, ErrDenied
		}
		return Grant{}, err
	}
	if g.Peer == "" || g.Peer != peer {
		return Grant{}, ErrDenied
	}
	switch g.State(s.now()) {
	case "revoked":
		return Grant{}, ErrRevoked
	case "expired":
		return Grant{}, ErrExpired
	}
	if write && !g.Write {
		return Grant{}, ErrDenied
	}
	return g, nil
}
