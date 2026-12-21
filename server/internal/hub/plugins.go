package hub

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/plugin"
)

// SetPlugins gives the hub its plugins (nil: none). Call before serving.
func (h *Hub) SetPlugins(m *plugin.Manager) { h.plugins = m }

// pluginRefuses asks auth plugins about a device signing in.
func (h *Hub) pluginRefuses(ctx context.Context, id, ip string) (bool, string) {
	if h.plugins == nil {
		return false, ""
	}
	ps := h.plugins.Registry.With("auth:check", "")
	if len(ps) == 0 {
		return false, ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ok, why := plugin.Allow(ctx, ps, plugin.AuthRequest{Where: "server", Device: id, Addr: ip})
	return !ok, why
}

// dropStore is the storage plugin keeping drops, or nil.
func (h *Hub) dropStore() *plugin.ObjectStore {
	name := h.cfg.Plugins.DropStorage
	if h.plugins == nil || name == "" {
		return nil
	}
	p := h.plugins.Registry.Get(name)
	if p == nil || !p.Caps.Has("storage:backend", "") {
		return nil
	}
	return &plugin.ObjectStore{P: p}
}

// offloadDrop moves a finished drop to the storage plugin; on failure it
// stays on disk and is served from there.
func (h *Hub) offloadDrop(ctx context.Context, id string, size int64) {
	o := h.dropStore()
	if o == nil {
		if h.cfg.Plugins.DropStorage != "" {
			h.log.Warn("drop kept on disk: drop storage plugin is not running", "plugin", h.cfg.Plugins.DropStorage)
		}
		return
	}
	f, err := os.Open(h.dropPath(id))
	if err != nil {
		return
	}
	defer f.Close()
	if err := o.Put(ctx, id, f, size); err != nil {
		h.log.Error("drop kept on disk: storage plugin failed", "plugin", o.P.Name, "err", err)
		return
	}
	f.Close()
	os.Remove(h.dropPath(id))
}

// servePluginDrop serves a drop the storage plugin holds, honouring a
// "bytes=N-" range (downloads resume that way).
func (h *Hub) servePluginDrop(w http.ResponseWriter, r *http.Request, id string, size int64) {
	o := h.dropStore()
	if o == nil {
		http.Error(w, "this drop's storage is unavailable", http.StatusServiceUnavailable)
		return
	}
	var off int64
	if rg := r.Header.Get("Range"); rg != "" {
		n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"), 10, 64)
		if err != nil || !strings.HasPrefix(rg, "bytes=") || !strings.HasSuffix(rg, "-") || n < 0 || n > size {
			w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
			http.Error(w, "only bytes=N- ranges", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		off = n
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(size-off, 10))
	if off > 0 {
		w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(off, 10)+"-"+strconv.FormatInt(size-1, 10)+"/"+strconv.FormatInt(size, 10))
		w.WriteHeader(http.StatusPartialContent)
	}
	if r.Method == http.MethodHead {
		return
	}
	if err := o.Get(r.Context(), id, off, w); err != nil {
		h.log.Error("serving a drop from its storage plugin", "plugin", o.P.Name, "err", err)
	}
}

// removePluginDrop deletes a drop from the storage plugin, if it has it.
func (h *Hub) removePluginDrop(ctx context.Context, id string) {
	if o := h.dropStore(); o != nil {
		if err := o.Delete(ctx, id); err != nil && !errors.Is(err, io.EOF) {
			h.log.Debug("storage plugin delete", "plugin", o.P.Name, "err", err)
		}
	}
}
