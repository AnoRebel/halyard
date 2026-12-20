// Package peers stores the devices this device has paired with.
package peers

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Peer is a paired device with a verified identity key.
type Peer struct {
	ID       string            `json:"id"`
	Name     string            `json:"name,omitempty"`
	Key      ed25519.PublicKey `json:"key"`
	Addrs    []string          `json:"addrs,omitempty"` // last known addresses
	PairedAt time.Time         `json:"paired_at"`
}

// ErrNotFound is returned when no peer matches.
var ErrNotFound = errors.New("peer not found (pair with it first: halyard pair)")

// Store is a JSON file of peers (0600).
type Store struct {
	mu   sync.Mutex
	path string
	temp []Peer // trusted for this process only (one-shot codes); never saved
}

// Open returns the store in stateDir.
func Open(stateDir string) *Store { return &Store{path: filepath.Join(stateDir, "peers.json")} }

func (s *Store) load() ([]Peer, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ps []Peer
	return ps, json.Unmarshal(b, &ps)
}

func (s *Store) save(ps []Peer) error {
	sort.Slice(ps, func(i, j int) bool { return ps[i].ID < ps[j].ID })
	b, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// List returns all peers.
func (s *Store) List() ([]Peer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Put adds or updates a peer (matched by ID).
func (s *Store) Put(p Peer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.load()
	if err != nil {
		return err
	}
	for i := range ps {
		if ps[i].ID == p.ID {
			if p.Name == "" {
				p.Name = ps[i].Name
			}
			ps[i] = p
			return s.save(ps)
		}
	}
	return s.save(append(ps, p))
}

// Remove deletes the peer matching ref.
func (s *Store) Remove(ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.load()
	if err != nil {
		return err
	}
	p, err := find(ps, ref)
	if err != nil {
		return err
	}
	out := ps[:0]
	for _, q := range ps {
		if q.ID != p.ID {
			out = append(out, q)
		}
	}
	return s.save(out)
}

// Find resolves ref: an exact name, or an ID or unique ID prefix (dashes
// from the display form are ignored).
func (s *Store) Find(ref string) (Peer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.load()
	if err != nil {
		return Peer{}, err
	}
	return find(append(ps, s.temp...), ref)
}

// Trust makes p known for the life of this Store without saving it (a
// one-shot code exchange): Find and ByKey see it, List does not.
func (s *Store) Trust(p Peer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.temp = append(slices.DeleteFunc(s.temp, func(q Peer) bool { return q.ID == p.ID }), p)
}

// ByKey returns the peer with key, if paired.
func (s *Store) ByKey(key ed25519.PublicKey) (Peer, bool) {
	ps, _ := s.List()
	s.mu.Lock()
	ps = append(ps, s.temp...)
	s.mu.Unlock()
	for _, p := range ps {
		if p.Key.Equal(key) {
			return p, true
		}
	}
	return Peer{}, false
}

func find(ps []Peer, ref string) (Peer, error) {
	for _, p := range ps {
		if p.Name != "" && p.Name == ref {
			return p, nil
		}
	}
	id := strings.ToLower(strings.ReplaceAll(ref, "-", ""))
	var match []Peer
	for _, p := range ps {
		if id != "" && strings.HasPrefix(p.ID, id) {
			match = append(match, p)
		}
	}
	switch len(match) {
	case 1:
		return match[0], nil
	case 0:
		return Peer{}, fmt.Errorf("%w: %q", ErrNotFound, ref)
	}
	return Peer{}, fmt.Errorf("%q matches %d peers; use more characters", ref, len(match))
}
