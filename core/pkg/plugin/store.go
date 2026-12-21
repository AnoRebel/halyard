package plugin

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

// Manifest is plugin.json. The publisher signs its exact bytes
// (plugin.json.sig: base64 Ed25519 over their SHA-256, as releases are
// signed); SHA256 pins plugin.wasm.
type Manifest struct {
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	ABI          string   `json:"abi"`
	Publisher    string   `json:"publisher"` // base64 Ed25519 public key
	Description  string   `json:"description,omitempty"`
	Capabilities []string `json:"capabilities"`
	SHA256       string   `json:"sha256"`               // hex, of plugin.wasm
	UpdateURL    string   `json:"update_url,omitempty"` // where the next plugin.json is published
}

// Package is a plugin as published: the three files, checked.
type Package struct {
	Manifest Manifest
	raw, sig []byte
	wasm     []byte
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)

// Errors a package can fail with.
var (
	ErrTampered     = errors.New("plugin.wasm does not match the signed plugin.json")
	ErrBadSig       = errors.New("plugin.json's signature is not valid for its publisher key")
	ErrPinned       = errors.New("signed by a different publisher than the installed plugin")
	ErrNotInstalled = errors.New("no plugin named")
)

// Fingerprint is a short form of a publisher key for people to compare.
func Fingerprint(pub string) string {
	b, err := base64.StdEncoding.DecodeString(pub)
	if err != nil {
		return "?"
	}
	h := sha256.Sum256(b)
	x := strings.ToUpper(hex.EncodeToString(h[:8]))
	return x[:4] + "-" + x[4:8] + "-" + x[8:12] + "-" + x[12:]
}

// SignManifest signs plugin.json bytes with a publisher key, giving the
// content of plugin.json.sig.
func SignManifest(key ed25519.PrivateKey, raw []byte) (string, error) {
	a, err := update.Sign(key, bytes.NewReader(raw))
	return a.Signature, err
}

// NewPackage checks a published plugin: the signature over plugin.json by
// the key it names, the wasm checksum, the name, the ABI and the
// capability names.
func NewPackage(raw, sig, wasm []byte) (*Package, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("plugin.json: %w", err)
	}
	if !nameRE.MatchString(m.Name) {
		return nil, fmt.Errorf("plugin name %q: use a-z, 0-9 and -", m.Name)
	}
	if m.ABI != ABI {
		return nil, fmt.Errorf("plugin %s is built for %s; this Halyard supports %s", m.Name, m.ABI, ABI)
	}
	if _, err := ParseCaps(m.Capabilities); err != nil {
		return nil, fmt.Errorf("plugin %s: %w", m.Name, err)
	}
	pub, err := update.ParsePublicKey(m.Publisher)
	if err != nil {
		return nil, fmt.Errorf("plugin %s: publisher key: %w", m.Name, err)
	}
	d := sha256.Sum256(raw)
	a := update.Artifact{DigestAlgo: update.DigestAlgo, Digest: base64.StdEncoding.EncodeToString(d[:]),
		SignatureAlgo: update.SignatureAlgo, Signature: strings.TrimSpace(string(sig))}
	if err := update.Verify(pub, a, bytes.NewReader(raw)); err != nil {
		return nil, ErrBadSig
	}
	w := sha256.Sum256(wasm)
	if !strings.EqualFold(hex.EncodeToString(w[:]), m.SHA256) {
		return nil, ErrTampered
	}
	return &Package{m, raw, sig, wasm}, nil
}

// ReadPackage reads plugin.json, plugin.json.sig and plugin.wasm from dir.
func ReadPackage(dir string) (*Package, error) {
	var b [3][]byte
	for i, n := range []string{"plugin.json", "plugin.json.sig", "plugin.wasm"} {
		var err error
		if b[i], err = os.ReadFile(filepath.Join(dir, n)); err != nil {
			return nil, err
		}
	}
	return NewPackage(b[0], b[1], b[2])
}

// Info is an installed plugin's state.
type Info struct {
	Manifest
	Fingerprint string    `json:"fingerprint"`
	Enabled     bool      `json:"enabled"`
	Approved    []string  `json:"approved"`          // capabilities the user approved
	Pending     []string  `json:"pending,omitempty"` // requested, not yet approved
	Error       string    `json:"error,omitempty"`   // why it was turned off
	Staged      *Manifest `json:"staged,omitempty"`  // an update waiting for approval
}

type record struct {
	Enabled   bool     `json:"enabled"`
	Approved  []string `json:"approved"`
	Publisher string   `json:"publisher"` // pinned at install
	Error     string   `json:"error,omitempty"`
}

// Store keeps installed plugins under stateDir/plugins: one folder per
// plugin (its package, a staged update, its data) and state.json.
type Store struct {
	dir string
	mu  sync.Mutex
}

func OpenStore(stateDir string) *Store { return &Store{dir: filepath.Join(stateDir, "plugins")} }

func (s *Store) state() (map[string]record, error) {
	m := map[string]record{}
	b, err := os.ReadFile(filepath.Join(s.dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	return m, json.Unmarshal(b, &m)
}

func (s *Store) save(m map[string]record) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "state.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, "state.json"))
}

func (s *Store) write(dir string, p *Package) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for n, b := range map[string][]byte{"plugin.json": p.raw, "plugin.json.sig": p.sig, "plugin.wasm": p.wasm} {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) pkgDir(name string) string    { return filepath.Join(s.dir, name, "current") }
func (s *Store) stagedDir(name string) string { return filepath.Join(s.dir, name, "staged") }

// DataDir is the plugin's own storage area (storage:namespace).
func (s *Store) DataDir(name string) string { return filepath.Join(s.dir, name, "data") }

func (s *Store) info(name string, r record) (Info, error) {
	p, err := ReadPackage(s.pkgDir(name))
	if err != nil {
		return Info{}, fmt.Errorf("plugin %s: %w", name, err)
	}
	in := Info{Manifest: p.Manifest, Fingerprint: Fingerprint(r.Publisher), Enabled: r.Enabled, Approved: r.Approved, Error: r.Error}
	want := p.Manifest.Capabilities
	if sp, err := ReadPackage(s.stagedDir(name)); err == nil {
		in.Staged, want = &sp.Manifest, sp.Manifest.Capabilities
	}
	for _, c := range want {
		if !slices.Contains(r.Approved, c) {
			in.Pending = append(in.Pending, c)
		}
	}
	return in, nil
}

// List returns installed plugins, by name.
func (s *Store) List() ([]Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(st))
	for n := range st {
		names = append(names, n)
	}
	slices.Sort(names)
	var out []Info
	for _, n := range names {
		in, err := s.info(n, st[n])
		if err != nil {
			in = Info{Manifest: Manifest{Name: n}, Error: err.Error()}
		}
		out = append(out, in)
	}
	return out, nil
}

// Get returns one installed plugin.
func (s *Store) Get(name string) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state()
	if err != nil {
		return Info{}, err
	}
	r, ok := st[name]
	if !ok {
		return Info{}, fmt.Errorf("%w: %s", ErrNotInstalled, name)
	}
	return s.info(name, r)
}

// Install adds a new plugin, disabled, with nothing approved; its
// publisher key is pinned. Approve shows and grants what it asks for.
func (s *Store) Install(p *Package) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state()
	if err != nil {
		return Info{}, err
	}
	n := p.Manifest.Name
	if _, ok := st[n]; ok {
		return Info{}, fmt.Errorf("plugin %s is already installed (use update)", n)
	}
	if err := s.write(s.pkgDir(n), p); err != nil {
		return Info{}, err
	}
	st[n] = record{Publisher: p.Manifest.Publisher, Approved: []string{}}
	if err := s.save(st); err != nil {
		return Info{}, err
	}
	return s.info(n, st[n])
}

// Update replaces an installed plugin with a newer version signed by the
// pinned publisher. If it asks for capabilities not yet approved it is
// staged and the plugin is turned off until Approve.
func (s *Store) Update(p *Package) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state()
	if err != nil {
		return Info{}, err
	}
	n := p.Manifest.Name
	r, ok := st[n]
	if !ok {
		return Info{}, fmt.Errorf("%w: %s", ErrNotInstalled, n)
	}
	if p.Manifest.Publisher != r.Publisher {
		return Info{}, fmt.Errorf("plugin %s: %w (installed %s, update %s)", n, ErrPinned, Fingerprint(r.Publisher), Fingerprint(p.Manifest.Publisher))
	}
	cur, err := ReadPackage(s.pkgDir(n))
	if err == nil && !update.Newer(p.Manifest.Version, cur.Manifest.Version) {
		return Info{}, fmt.Errorf("plugin %s %s is not newer than %s", n, p.Manifest.Version, cur.Manifest.Version)
	}
	os.RemoveAll(s.stagedDir(n))
	if slices.ContainsFunc(p.Manifest.Capabilities, func(c string) bool { return !slices.Contains(r.Approved, c) }) {
		if err := s.write(s.stagedDir(n), p); err != nil {
			return Info{}, err
		}
		r.Enabled = false
	} else if err := s.write(s.pkgDir(n), p); err != nil {
		return Info{}, err
	}
	st[n] = r
	if err := s.save(st); err != nil {
		return Info{}, err
	}
	return s.info(n, r)
}

// Approve grants what the plugin (or its staged update, which then takes
// its place) asks for and turns it on.
func (s *Store) Approve(name string) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state()
	if err != nil {
		return Info{}, err
	}
	r, ok := st[name]
	if !ok {
		return Info{}, fmt.Errorf("%w: %s", ErrNotInstalled, name)
	}
	if _, err := os.Stat(s.stagedDir(name)); err == nil {
		os.RemoveAll(s.pkgDir(name))
		if err := os.Rename(s.stagedDir(name), s.pkgDir(name)); err != nil {
			return Info{}, err
		}
	}
	p, err := ReadPackage(s.pkgDir(name))
	if err != nil {
		return Info{}, err
	}
	r.Approved, r.Enabled, r.Error = p.Manifest.Capabilities, true, ""
	st[name] = r
	if err := s.save(st); err != nil {
		return Info{}, err
	}
	return s.info(name, r)
}

// SetEnabled turns a plugin on or off. It can only be turned on with all
// it asks for approved; reason says why it was turned off (faults).
func (s *Store) SetEnabled(name string, on bool, reason string) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state()
	if err != nil {
		return Info{}, err
	}
	r, ok := st[name]
	if !ok {
		return Info{}, fmt.Errorf("%w: %s", ErrNotInstalled, name)
	}
	in, err := s.info(name, r)
	if err != nil {
		return Info{}, err
	}
	if on && len(in.Pending) > 0 {
		return Info{}, fmt.Errorf("plugin %s asks for %s: approve it first", name, strings.Join(in.Pending, ", "))
	}
	r.Enabled, r.Error = on, reason
	st[name] = r
	if err := s.save(st); err != nil {
		return Info{}, err
	}
	return s.info(name, r)
}

// Remove deletes a plugin, its data included.
func (s *Store) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.state()
	if err != nil {
		return err
	}
	if _, ok := st[name]; !ok {
		return fmt.Errorf("%w: %s", ErrNotInstalled, name)
	}
	delete(st, name)
	if err := s.save(st); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(s.dir, name))
}

// Load starts an enabled plugin with its approved capabilities. The wasm
// is checked against the signed manifest again (it's on disk).
func (s *Store) Load(ctx context.Context, name string, limits Limits, host map[string]HostFunc) (*Plugin, error) {
	in, err := s.Get(name)
	if err != nil {
		return nil, err
	}
	if !in.Enabled {
		return nil, fmt.Errorf("plugin %s is turned off", name)
	}
	p, err := ReadPackage(s.pkgDir(name))
	if err != nil {
		return nil, err
	}
	caps, err := ParseCaps(in.Approved)
	if err != nil {
		return nil, err
	}
	pl, err := Load(ctx, name, p.wasm, caps, limits, host)
	if err != nil {
		return nil, err
	}
	pl.data = s.DataDir(name)
	return pl, nil
}
