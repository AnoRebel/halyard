package engine

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
)

var transferList = transfer.List

// pluginCallTimeout bounds what the engine waits for plugins around a
// session (transforms, auth checks).
const pluginCallTimeout = 10 * time.Second

// Plugins is the engine's plugin manager, or nil.
func (e *Engine) Plugins() *plugin.Manager { return e.cfg.Plugins }

func (e *Engine) pluginReg() *plugin.Registry {
	if e.cfg.Plugins == nil {
		return nil
	}
	return e.cfg.Plugins.Registry
}

func (e *Engine) pluginLog(format string, a ...any) {
	if e.cfg.Plugins != nil {
		e.cfg.Plugins.Logf(format, a...)
	}
}

// sources is the overlays plus every discovery plugin.
func (e *Engine) sources() []OverlaySource {
	r := e.pluginReg()
	if r == nil {
		return e.overlays
	}
	out := append([]OverlaySource(nil), e.overlays...)
	for _, p := range r.With("discovery:provide", "") {
		out = append(out, plugin.Discovery{P: p})
	}
	return out
}

// pluginAllows asks auth plugins whether a paired device may send to us.
func (e *Engine) pluginAllows(ctx context.Context, id, name string) bool {
	r := e.pluginReg()
	if r == nil {
		return true
	}
	ps := r.With("auth:check", "")
	if len(ps) == 0 {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, pluginCallTimeout)
	defer cancel()
	ok, why := plugin.Allow(ctx, ps, plugin.AuthRequest{Where: "transfer", Device: id, Name: name})
	if !ok {
		e.pluginLog("transfer from %s declined: %s", id, why)
	}
	return ok
}

// pluginTransform runs the manifest transforms over what would be sent:
// which files to keep (nil: all) and metadata. A failing transform is
// skipped (and counted against its plugin); the send goes on.
func (e *Engine) pluginTransform(ctx context.Context, paths []string, names map[string]string) (func(string) bool, map[string]string) {
	r := e.pluginReg()
	if r == nil {
		return nil, nil
	}
	ps := r.With("manifest:transform", "")
	if len(ps) == 0 {
		return nil, nil
	}
	listed, err := transferList(paths, names)
	if err != nil {
		return nil, nil // Prepare will report it
	}
	entries := make([]plugin.ManifestEntry, len(listed))
	for i, l := range listed {
		entries[i] = plugin.ManifestEntry{Path: l.Path, Size: l.Size}
	}
	ctx, cancel := context.WithTimeout(ctx, pluginCallTimeout)
	defer cancel()
	var meta map[string]string
	for _, p := range ps {
		res, err := plugin.Transform(ctx, p, entries)
		if err != nil {
			e.pluginLog("plugin %s transform skipped: %v", p.Name, err)
			continue
		}
		kept := entries[:0:0]
		keep := map[string]bool{}
		for _, k := range res.Keep {
			keep[k] = true
		}
		for _, en := range entries {
			if keep[en.Path] {
				kept = append(kept, en)
			}
		}
		entries = kept
		for k, v := range res.Meta {
			if meta == nil {
				meta = map[string]string{}
			}
			meta[k] = v
		}
	}
	keep := make(map[string]bool, len(entries))
	for _, en := range entries {
		keep[en.Path] = true
	}
	return func(rel string) bool { return keep[rel] }, meta
}

// afterSession hands received files to the chosen storage plugin, then
// tells session hooks. It never changes the session's outcome.
func (e *Engine) afterSession(i SessionInfo) {
	r := e.pluginReg()
	if r == nil {
		return
	}
	ctx := context.Background()
	if i.Direction == "receive" && (i.State == StateCompleted || i.State == StatePartial) {
		e.storeReceived(ctx, r, i.Paths)
	}
	ev := map[string]string{StateCompleted: "done", StatePartial: "done", StateFailed: "failed"}[i.State]
	if ev == "" {
		return
	}
	s := plugin.SessionInfo{Event: ev, Session: i.ID, Direction: i.Direction, Files: i.Paths, Bytes: i.TotalBytes, Error: i.Error}
	if len(i.Peers) > 0 {
		s.Peer = i.Peers[0].ID
	}
	for _, err := range plugin.Hook(ctx, r, s) {
		e.pluginLog("hook: %v", err)
	}
}

func (e *Engine) storeReceived(ctx context.Context, r *plugin.Registry, paths []string) {
	name := e.ReceiveSettings().Store
	if name == "" || len(paths) == 0 {
		return
	}
	p := r.Get(name)
	if p == nil || !p.Caps.Has("storage:backend", "") {
		e.pluginLog("received files kept here: storage plugin %s is not running", name)
		return
	}
	dest := e.ReceiveSettings().Dest
	for _, rel := range paths { // relative to the receive folder
		abs := rel
		if !filepath.IsAbs(rel) {
			abs = filepath.Join(dest, rel)
		} else if r, err := filepath.Rel(dest, rel); err == nil && filepath.IsLocal(r) {
			rel = r
		} else {
			rel = filepath.Base(rel)
		}
		if err := plugin.StoreFile(ctx, p, abs, filepath.ToSlash(rel)); err != nil {
			e.pluginLog("plugin %s could not store %s (kept here): %v", name, rel, err)
			continue
		}
		os.Remove(abs)
	}
}
