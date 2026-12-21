package plugin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Extension points. A plugin provides one by holding its capability and
// implementing its methods; the registry checks both when it's added.
var extensions = map[string][][]string{ // capability kind -> method sets (any one)
	"discovery:provide":  {{"discover"}},
	"transport:scheme":   {{"dial", "send", "recv", "close"}},
	"storage:backend":    {{"store"}, {"put", "get", "delete"}}, // device receive target; server drop store
	"auth:check":         {{"allow"}},
	"manifest:transform": {{"transform"}},
	"session:hook":       {{"hook"}},
}

// ErrInvalidOutput wraps a plugin answer that failed validation; it is
// reported as a Fault (counts toward auto-disable).
var ErrInvalidOutput = errors.New("invalid output")

func invalid(p *Plugin, format string, a ...any) error {
	return &Fault{p.Name, fmt.Errorf("%w: %s", ErrInvalidOutput, fmt.Sprintf(format, a...))}
}

// Registry holds the enabled plugins by name.
type Registry struct {
	mu      sync.RWMutex
	plugins map[string]*Plugin
}

func NewRegistry() *Registry { return &Registry{plugins: map[string]*Plugin{}} }

// Add registers p after checking that it implements the methods of every
// extension point its capabilities name.
func (r *Registry) Add(ctx context.Context, p *Plugin) error {
	var have []string
	if err := p.Call(ctx, "halyard.methods", nil, &have); err != nil {
		return err
	}
	for _, c := range p.Caps {
		sets, ok := extensions[c.Kind]
		if !ok {
			continue
		}
		if !slices.ContainsFunc(sets, func(set []string) bool {
			return !slices.ContainsFunc(set, func(m string) bool { return !slices.Contains(have, m) })
		}) {
			return fmt.Errorf("plugin %s holds %s but doesn't implement %s", p.Name, c.Kind, strings.Join(sets[0], ", "))
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.plugins[p.Name]; dup {
		return fmt.Errorf("plugin %s is already loaded", p.Name)
	}
	r.plugins[p.Name] = p
	return nil
}

// Remove unregisters and stops a plugin.
func (r *Registry) Remove(ctx context.Context, name string) {
	r.mu.Lock()
	p := r.plugins[name]
	delete(r.plugins, name)
	r.mu.Unlock()
	if p != nil {
		p.Close(ctx)
	}
}

// Get returns a loaded plugin.
func (r *Registry) Get(name string) *Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.plugins[name]
}

// With lists the plugins holding capability kind (with argument arg, if
// not empty; kind "" lists every plugin), sorted by name.
func (r *Registry) With(kind, arg string) []*Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var ps []*Plugin
	for _, p := range r.plugins {
		if kind == "" || slices.ContainsFunc(p.Caps, func(c Cap) bool { return c.Kind == kind && (arg == "" || c.Arg == arg || c.Arg == "*") }) {
			ps = append(ps, p)
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return ps
}

// Validation limits for plugin answers.
const (
	maxPeers     = 256
	maxAddrs     = 16
	maxText      = 128
	maxMeta      = 32
	maxMetaValue = 1024
)

func text(s string, max int) bool {
	return utf8.ValidString(s) && len(s) <= max && !strings.ContainsAny(s, "\x00\n\r")
}

// DiscoveredPeer is what a discovery plugin reports: a claimed device ID
// (checked by the signed hello before it's trusted), a name, and
// "host:port" addresses (or "<scheme>://..." for a plugin transport).
type DiscoveredPeer struct {
	ID    string   `json:"id,omitempty"`
	Name  string   `json:"name,omitempty"`
	Addrs []string `json:"addrs"`
}

// Discovery adapts a discovery plugin to the engine's overlay sources.
type Discovery struct{ P *Plugin }

// Peers asks the plugin for peers and validates them.
func (d Discovery) Peers(ctx context.Context) ([]discovery.Peer, error) {
	var got []DiscoveredPeer
	if err := d.P.Call(ctx, "discover", nil, &got); err != nil {
		return nil, err
	}
	if len(got) > maxPeers {
		return nil, invalid(d.P, "%d peers (at most %d)", len(got), maxPeers)
	}
	now := time.Now()
	out := make([]discovery.Peer, 0, len(got))
	for _, g := range got {
		if !text(g.ID, maxText) || !text(g.Name, maxText) || len(g.Addrs) == 0 || len(g.Addrs) > maxAddrs {
			return nil, invalid(d.P, "peer %.40q", g.Name)
		}
		p := discovery.Peer{ID: g.ID, Name: g.Name, Source: "plugin:" + d.P.Name, Seen: now}
		for _, a := range g.Addrs {
			ep, ok := endpoint(a)
			if !ok {
				return nil, invalid(d.P, "address %.80q", a)
			}
			p.Endpoints = append(p.Endpoints, ep)
		}
		out = append(out, p)
	}
	return out, nil
}

// endpoint reads "host:port" (direct QUIC) or "<scheme>://rest" (a plugin
// transport named "plugin:<scheme>").
func endpoint(a string) (transport.Endpoint, bool) {
	if len(a) > 256 || !text(a, 256) {
		return transport.Endpoint{}, false
	}
	if scheme, rest, ok := strings.Cut(a, "://"); ok {
		if scheme == "" || rest == "" || strings.ContainsAny(scheme, ":/ ") {
			return transport.Endpoint{}, false
		}
		return transport.Endpoint{Transport: "plugin", Addr: a}, true
	}
	if _, _, err := net.SplitHostPort(a); err != nil {
		return transport.Endpoint{}, false
	}
	return transport.Endpoint{Transport: "lan", Addr: a}, true
}

// AuthRequest is what an auth plugin is asked about. Where is "server"
// (a device signing in to halyard-server) or "transfer" (a paired device
// sending to this one).
type AuthRequest struct {
	Where  string `json:"where"`
	Device string `json:"device"`
	Name   string `json:"name,omitempty"`
	Addr   string `json:"addr,omitempty"`
}

// Allow asks every auth plugin in turn; the first refusal wins. A plugin
// that fails refuses too (fail closed): an auth plugin can only say no.
func Allow(ctx context.Context, ps []*Plugin, req AuthRequest) (bool, string) {
	for _, p := range ps {
		var r struct {
			Allow  bool   `json:"allow"`
			Reason string `json:"reason,omitempty"`
		}
		if err := p.Call(ctx, "allow", req, &r); err != nil {
			return false, "plugin " + p.Name + " failed"
		}
		if !r.Allow {
			reason := r.Reason
			if !text(reason, 200) {
				reason = ""
			}
			return false, strings.TrimSpace("refused by plugin " + p.Name + ": " + reason)
		}
	}
	return true, ""
}

// ManifestEntry is one file as a manifest transform sees it.
type ManifestEntry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// TransformResult is what a transform may return: a subset of the entries
// (it cannot add any) and metadata for the manifest.
type TransformResult struct {
	Keep []string          `json:"keep"`
	Meta map[string]string `json:"meta,omitempty"`
}

// Transform runs a manifest transform and checks its answer.
func Transform(ctx context.Context, p *Plugin, entries []ManifestEntry) (TransformResult, error) {
	var r TransformResult
	if err := p.Call(ctx, "transform", entries, &r); err != nil {
		return r, err
	}
	known := make(map[string]bool, len(entries))
	for _, e := range entries {
		known[e.Path] = true
	}
	for _, k := range r.Keep {
		if !known[k] {
			return TransformResult{}, invalid(p, "keeps %.80q, which isn't in the manifest", k)
		}
	}
	if len(r.Meta) > maxMeta {
		return TransformResult{}, invalid(p, "%d metadata keys (at most %d)", len(r.Meta), maxMeta)
	}
	for k, v := range r.Meta {
		if !text(k, 64) || !utf8.ValidString(v) || len(v) > maxMetaValue {
			return TransformResult{}, invalid(p, "metadata %.40q", k)
		}
	}
	return r, nil
}

// SessionInfo is what a post-transfer hook is told.
type SessionInfo struct {
	Event     string   `json:"event"` // done | failed
	Session   string   `json:"session"`
	Direction string   `json:"direction"` // send | receive
	Peer      string   `json:"peer"`
	Files     []string `json:"files,omitempty"`
	Bytes     int64    `json:"bytes"`
	Error     string   `json:"error,omitempty"`
}

// Hook tells every plugin holding session:hook:<event> (or *) about s.
// Hooks run after the transfer; their failures are returned, never
// affect the transfer.
func Hook(ctx context.Context, r *Registry, s SessionInfo) []error {
	var errs []error
	for _, p := range r.With("session:hook", s.Event) {
		if err := p.Call(ctx, "hook", s, nil); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}
