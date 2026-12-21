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
	"sync"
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
	p, err := m.Store.Load(ctx, name, m.Limits, m.methods())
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
	if p.data == "" || !p.Caps.Has("storage:namespace", a.Namespace) || !keyRE.MatchString(a.Namespace) {
		return "", a, ErrDenied
	}
	if a.Key != "" && (!keyRE.MatchString(a.Key) || a.Key == "." || a.Key == "..") {
		return "", a, fmt.Errorf("storage key %.40q: use A-Z a-z 0-9 . _ -", a.Key)
	}
	return filepath.Join(p.data, a.Namespace), a, nil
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
