// Package foldersync keeps a folder in step with a folder on another
// device: a pair on each side, an index of each folder, and the state both
// agreed at the last sync (the base), from which changes and conflicts are
// worked out.
package foldersync

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/atomicfile"
	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/grants"
)

// Conflict policies, as seen from the device that holds the pair.
const (
	KeepBoth     = "keep-both" // default: the other version becomes a conflict copy
	PreferLocal  = "prefer-local"
	PreferRemote = "prefer-remote"
	Newest       = "newest" // later modification time; ties go to the larger content ID
)

// Policies lists the conflict policies.
var Policies = []string{KeepBoth, PreferLocal, PreferRemote, Newest}

// Compatible reports whether a pair's policy on one device agrees with its
// policy on the other: they must pick the same winner.
func Compatible(local, remote string) bool {
	switch local {
	case PreferLocal:
		return remote == PreferRemote
	case PreferRemote:
		return remote == PreferLocal
	}
	return local == remote
}

// Pair is one side of a folder sync: this device's folder and the device
// it syncs with. Both sides hold a pair with the same ID.
type Pair struct {
	ID       string       `json:"id"`
	Peer     string       `json:"peer"` // device ID
	Root     string       `json:"root"` // canonical absolute folder
	Include  []string     `json:"include,omitempty"`
	Exclude  []string     `json:"exclude,omitempty"`
	Skip     []string     `json:"skip,omitempty"` // folders inside Root this device leaves out (paths, not patterns)
	Policy   string       `json:"policy"`
	Enabled  bool         `json:"enabled"`
	Chunking chunk.Params `json:"chunking"` // both sides cut identical chunks
	Created  time.Time    `json:"created"`
	Last     *Result      `json:"last,omitempty"`
}

// Result is the outcome of one sync run.
type Result struct {
	At        time.Time `json:"at"`
	DryRun    bool      `json:"dry_run,omitempty"`
	Error     string    `json:"error,omitempty"`
	Paused    bool      `json:"paused,omitempty"` // the device couldn't be reached; retried later
	Pulled    []string  `json:"pulled,omitempty"`
	Pushed    []string  `json:"pushed,omitempty"`
	Deleted   []string  `json:"deleted,omitempty"`     // here
	Removed   []string  `json:"removed,omitempty"`     // on the other device
	Conflicts []string  `json:"conflicts,omitempty"`   // paths that conflicted (how each was resolved: Resolved)
	Resolved  []string  `json:"resolved,omitempty"`    // "path: how", in step with Conflicts
	Bytes     int64     `json:"bytes"`                 // chunk bytes moved
	Errors    []string  `json:"file_errors,omitempty"` // "path: error" for files skipped this run
}

// Store is the JSON file of sync pairs (0600) plus a folder per pair for its
// index and base.
type Store struct {
	mu    sync.Mutex // the pairs' file
	state sync.Mutex // indexes and bases, when a pair's filters matter to them
	dir   string
}

// Open returns the store in stateDir.
func Open(stateDir string) *Store { return &Store{dir: stateDir} }

func (s *Store) file() string { return filepath.Join(s.dir, "sync.json") }

// Dir is where a pair keeps its index and base.
func (s *Store) Dir(id string) string { return filepath.Join(s.dir, "sync", id) }

func (s *Store) load() ([]Pair, error) {
	b, err := os.ReadFile(s.file())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ps []Pair
	return ps, json.Unmarshal(b, &ps)
}

func (s *Store) save(ps []Pair) error {
	sort.Slice(ps, func(i, j int) bool { return ps[i].Created.Before(ps[j].Created) })
	return writeJSON(s.file(), ps)
}

func writeJSON(file string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(file, b)
}

// ErrNotFound: no pair with that ID.
var ErrNotFound = errors.New("sync pair not found")

// Add stores a new pair. An empty ID makes one (the first device); the
// other device adds its side with the same ID. Policy defaults to
// keep-both and Chunking to chunk.Default.
func (s *Store) Add(p Pair) (Pair, error) {
	root, err := grants.CanonicalRoot(p.Root)
	if err != nil {
		return Pair{}, err
	}
	p.Root = root
	if p.Peer == "" {
		return Pair{}, errors.New("a sync pair needs a device")
	}
	if p.Policy == "" {
		p.Policy = KeepBoth
	}
	if !validPolicy(p.Policy) {
		return Pair{}, fmt.Errorf("unknown conflict policy %q (one of %s)", p.Policy, strings.Join(Policies, ", "))
	}
	if p.Chunking == (chunk.Params{}) {
		p.Chunking = chunk.Default
	}
	if err := p.Chunking.Validate(); err != nil {
		return Pair{}, err
	}
	for _, g := range append(append([]string{}, p.Include...), p.Exclude...) {
		if _, err := path.Match(g, ""); err != nil {
			return Pair{}, fmt.Errorf("bad pattern %q: %w", g, err)
		}
	}
	if p.ID == "" {
		var b [8]byte
		rand.Read(b[:])
		p.ID = hex.EncodeToString(b[:])
	} else if !validID(p.ID) {
		return Pair{}, fmt.Errorf("bad sync pair ID %q", p.ID)
	}
	p.Created, p.Last = time.Now().UTC(), nil
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.load()
	if err != nil {
		return Pair{}, err
	}
	for _, q := range ps {
		if q.ID == p.ID {
			return Pair{}, fmt.Errorf("sync pair %s exists already", p.ID)
		}
		if q.Root == p.Root || strings.HasPrefix(p.Root, q.Root+string(filepath.Separator)) || strings.HasPrefix(q.Root, p.Root+string(filepath.Separator)) {
			return Pair{}, fmt.Errorf("%s overlaps sync pair %s (%s)", p.Root, q.ID, q.Root)
		}
	}
	return p, s.save(append(ps, p))
}

func validPolicy(p string) bool {
	for _, q := range Policies {
		if p == q {
			return true
		}
	}
	return false
}

func validID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c == '-') {
			return false
		}
	}
	return true
}

// List returns every pair.
func (s *Store) List() ([]Pair, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Get returns one pair.
func (s *Store) Get(id string) (Pair, error) {
	ps, err := s.List()
	if err != nil {
		return Pair{}, err
	}
	for _, p := range ps {
		if p.ID == id {
			return p, nil
		}
	}
	return Pair{}, ErrNotFound
}

// Update changes a stored pair with f.
func (s *Store) Update(id string, f func(*Pair)) (Pair, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.load()
	if err != nil {
		return Pair{}, err
	}
	for i := range ps {
		if ps[i].ID == id {
			f(&ps[i])
			return ps[i], s.save(ps)
		}
	}
	return Pair{}, ErrNotFound
}

// SetSkip changes which folders inside the pair's folder this device
// leaves out (slash-separated paths). What was agreed about them is
// forgotten, so nothing deleted while they're left out counts as a
// deletion: a folder synced again is merged, and comes back if it's gone.
func (s *Store) SetSkip(id string, skip []string) (Pair, error) {
	skip = slices.Sorted(slices.Values(skip))
	var clean []string
	for _, k := range skip {
		if k == "." || k != path.Clean(k) || !fs.ValidPath(k) || strings.ContainsAny(k, "\\\x00") {
			return Pair{}, fmt.Errorf("%q isn't a folder inside the synced one", k)
		}
		if (Pair{Skip: clean}).Wanted(k, true) { // not in one that's left out already
			clean = append(clean, k)
		}
	}
	s.state.Lock()
	defer s.state.Unlock()
	p, err := s.Update(id, func(p *Pair) { p.Skip = clean })
	if err != nil {
		return Pair{}, err
	}
	base, err := s.LoadBase(id)
	if err != nil {
		return Pair{}, err
	}
	ix, err := s.LoadIndex(id)
	if err != nil {
		return Pair{}, err
	}
	for k, e := range ix {
		if !p.Wanted(k, e.Type == "dir") {
			delete(ix, k)
		}
	}
	if err := s.SaveBase(id, p.agreed(base)); err != nil {
		return Pair{}, err
	}
	return p, s.SaveIndex(id, ix)
}

// agreed returns base without the paths the pair's filters leave out.
func (p Pair) agreed(base Base) Base {
	out := make(Base, len(base))
	for k, st := range base {
		if p.Wanted(k, st == "d") {
			out[k] = st
		}
	}
	return out
}

// Remove deletes a pair and its index (never the folder's files).
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.load()
	if err != nil {
		return err
	}
	for i := range ps {
		if ps[i].ID == id {
			if err := s.save(append(ps[:i], ps[i+1:]...)); err != nil {
				return err
			}
			return os.RemoveAll(s.Dir(id))
		}
	}
	return ErrNotFound
}
