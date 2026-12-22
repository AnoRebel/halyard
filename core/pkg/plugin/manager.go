package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// MaxFaults is how many failures in a row turn a plugin off.
const MaxFaults = 3

// Manager runs the enabled plugins of a store: it loads them into its
// registry, counts their faults and turns off one that keeps failing.
type Manager struct {
	Store    *Store
	Registry *Registry
	Limits   Limits
	Host     map[string]HostFunc // extra host methods (log, plugin.caps, fs.*, storage.*, net.*, blob.* are always there)
	// Logf reports faults and auto-disables (audit). Never nil after New.
	Logf func(format string, a ...any)

	mu     sync.Mutex
	faults map[string]int
}

func NewManager(store *Store) *Manager {
	return &Manager{Store: store, Registry: NewRegistry(), faults: map[string]int{}, Logf: func(string, ...any) {}}
}

func (m *Manager) methods() map[string]HostFunc {
	h := FSMethods()
	maps.Copy(h, StorageMethods())
	maps.Copy(h, NetMethods())
	maps.Copy(h, BlobMethods())
	h["log"] = func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
		var a struct{ Message string }
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if len(a.Message) > 2000 {
			a.Message = a.Message[:2000] + "…"
		}
		m.Logf("plugin %s: %s", p.Name, a.Message)
		return nil, nil
	}
	h["plugin.caps"] = func(_ context.Context, p *Plugin, _ json.RawMessage) (any, error) { return p.Caps.Strings(), nil }
	maps.Copy(h, m.Host)
	return h
}

// Start loads every enabled plugin; one that fails to load is turned off
// with the reason, the rest still start.
func (m *Manager) Start(ctx context.Context) {
	ins, err := m.Store.List()
	if err != nil {
		m.Logf("plugins: %v", err)
		return
	}
	for _, in := range ins {
		if in.Enabled {
			if err := m.Enable(ctx, in.Name); err != nil {
				m.Logf("plugin %s: %v", in.Name, err)
			}
		}
	}
}

// Enable loads a plugin (already approved and enabled in the store, or
// turned on now) into the registry.
func (m *Manager) Enable(ctx context.Context, name string) error {
	if _, err := m.Store.SetEnabled(name, true, ""); err != nil {
		return err
	}
	m.Registry.Remove(ctx, name)
	l := m.Limits
	l.CacheDir = m.cacheDir()
	p, err := m.Store.Load(ctx, name, l, m.methods())
	if err == nil {
		p.onCall = m.observe
		err = m.Registry.Add(ctx, p)
		if err != nil {
			p.Close(ctx)
		}
	}
	if err != nil {
		m.Store.SetEnabled(name, false, err.Error())
		return err
	}
	m.mu.Lock()
	delete(m.faults, name)
	m.mu.Unlock()
	return nil
}

// Disable unloads a plugin and turns it off.
func (m *Manager) Disable(ctx context.Context, name, reason string) error {
	m.Registry.Remove(ctx, name)
	_, err := m.Store.SetEnabled(name, false, reason)
	return err
}

// observe runs after every call to a managed plugin.
func (m *Manager) observe(p *Plugin, err error) {
	var f *Fault
	m.mu.Lock()
	if !errors.As(err, &f) {
		delete(m.faults, p.Name)
		m.mu.Unlock()
		return
	}
	m.faults[p.Name]++
	n := m.faults[p.Name]
	m.mu.Unlock()
	m.Logf("plugin %s fault %d/%d: %v", p.Name, n, MaxFaults, f.Err)
	if n >= MaxFaults {
		reason := fmt.Sprintf("turned off after %d failures in a row: %v", n, f.Err)
		m.Logf("plugin %s %s", p.Name, reason)
		go m.Disable(context.Background(), p.Name, reason) // not under the plugin's lock
	}
}

// Storage host methods: storage.get/put/delete/list on the plugin's own
// data area, one folder per storage:namespace:<name> it holds.
var keyRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// storageName reports whether s can name a storage namespace or key: one
// file name, never "." or "..".
func storageName(s string) bool { return keyRE.MatchString(s) && s != "." && s != ".." }

const maxKeys = 1024

type storageArgs struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key,omitempty"`
	Value     []byte `json:"value,omitempty"`
}

func (p *Plugin) storageDir(raw json.RawMessage) (string, storageArgs, error) {
	var a storageArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", a, err
	}
	if p.data == "" || !p.Caps.Has("storage:namespace", a.Namespace) || !storageName(a.Namespace) {
		return "", a, ErrDenied
	}
	if a.Key != "" && !storageName(a.Key) {
		return "", a, fmt.Errorf("storage key %.40q: use A-Z a-z 0-9 . _ -", a.Key)
	}
	dir := filepath.Join(p.data, a.Namespace)
	if filepath.Dir(dir) != filepath.Clean(p.data) {
		return "", a, ErrDenied
	}
	return dir, a, nil
}

func StorageMethods() map[string]HostFunc {
	return map[string]HostFunc{
		"storage.get": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			dir, a, err := p.storageDir(raw)
			if err != nil {
				return nil, err
			}
			b, err := os.ReadFile(filepath.Join(dir, a.Key))
			if errors.Is(err, os.ErrNotExist) {
				return storageArgs{Key: a.Key}, nil
			}
			return storageArgs{Key: a.Key, Value: b}, err
		},
		"storage.put": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			dir, a, err := p.storageDir(raw)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, err
			}
			if es, _ := os.ReadDir(dir); len(es) >= maxKeys {
				if _, err := os.Stat(filepath.Join(dir, a.Key)); err != nil {
					return nil, fmt.Errorf("storage namespace %s is full (%d keys)", a.Namespace, maxKeys)
				}
			}
			return nil, os.WriteFile(filepath.Join(dir, a.Key), a.Value, 0o600)
		},
		"storage.delete": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			dir, a, err := p.storageDir(raw)
			if err != nil {
				return nil, err
			}
			if err := os.Remove(filepath.Join(dir, a.Key)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			return nil, nil
		},
		"storage.list": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			dir, _, err := p.storageDir(raw)
			if err != nil {
				return nil, err
			}
			es, err := os.ReadDir(dir)
			if errors.Is(err, os.ErrNotExist) {
				return []string{}, nil
			}
			keys := []string{}
			for _, e := range es {
				keys = append(keys, e.Name())
			}
			return keys, err
		},
	}
}

// Stop stops every running plugin.
func (m *Manager) Stop(ctx context.Context) {
	for _, p := range m.Registry.With("", "") {
		m.Registry.Remove(ctx, p.Name)
	}
}

// AuditLog returns a Logf that appends timestamped lines to
// <state>/plugins/audit.log: what plugins logged, faults, and plugins
// turned off.
func AuditLog(stateDir string) func(string, ...any) {
	path := filepath.Join(stateDir, "plugins", "audit.log")
	var mu sync.Mutex
	return func(format string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		os.MkdirAll(filepath.Dir(path), 0o700)
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), strings.ReplaceAll(fmt.Sprintf(format, a...), "\n", " "))
		f.Close()
	}
}

// Install adds a plugin from a package folder (off until approved).
func (m *Manager) Install(dir string) (Info, error) {
	p, err := ReadPackage(dir)
	if err != nil {
		return Info{}, err
	}
	return m.Store.Install(p)
}

// Update installs a newer version from dir; a running plugin is reloaded,
// or turned off if the update waits for approval.
func (m *Manager) Update(ctx context.Context, dir string) (Info, error) {
	p, err := ReadPackage(dir)
	if err != nil {
		return Info{}, err
	}
	in, err := m.Store.Update(p)
	if err != nil {
		return Info{}, err
	}
	m.pruneCache()
	if in.Enabled {
		err = m.Enable(ctx, in.Name)
	} else {
		m.Registry.Remove(ctx, in.Name)
	}
	if err != nil {
		return Info{}, err
	}
	return m.Store.Get(in.Name)
}

// Approve grants what a plugin asks for and starts it.
func (m *Manager) Approve(ctx context.Context, name string) (Info, error) {
	if _, err := m.Store.Approve(name); err != nil {
		return Info{}, err
	}
	m.pruneCache()
	err := m.Enable(ctx, name)
	in, gerr := m.Store.Get(name)
	if err == nil {
		err = gerr
	}
	return in, err
}

// Set turns a plugin on (starting it) or off.
func (m *Manager) Set(ctx context.Context, name string, on bool) (Info, error) {
	var err error
	if on {
		err = m.Enable(ctx, name)
	} else {
		err = m.Disable(ctx, name, "")
	}
	if err != nil {
		return Info{}, err
	}
	return m.Store.Get(name)
}

// Remove stops and uninstalls a plugin.
func (m *Manager) Remove(ctx context.Context, name string) error {
	m.Registry.Remove(ctx, name)
	if err := m.Store.Remove(name); err != nil {
		return err
	}
	m.pruneCache()
	return nil
}

// cacheDir holds compiled plugins, so starting one skips compiling it.
func (m *Manager) cacheDir() string {
	if m.Limits.CacheDir != "" {
		return m.Limits.CacheDir
	}
	return filepath.Join(m.Store.dir, ".cache")
}

// pruneCache empties the compile cache when the installed code changes, so
// replaced and removed plugins don't stay in it (about 18 MB each for Go).
// Entries are named by content hash, not plugin, so it can't drop just one;
// the plugins still installed compile once again at their next start.
// A cache directory set in Limits belongs to whoever set it and is left alone.
func (m *Manager) pruneCache() {
	if m.Limits.CacheDir != "" {
		return
	}
	_ = os.RemoveAll(m.cacheDir()) // only an optimisation: a stale cache wastes space, nothing else
}
