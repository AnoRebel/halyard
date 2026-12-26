// Package daemon serves the engine over a local HTTP/JSON API, so the CLI,
// the desktop app, and other local clients share one session store.
//
// The API listens on an owner-only unix socket (Unix) or loopback TCP
// (Windows). Every request needs the token from <state>/daemon.token in an
// "Authorization: Bearer <token>" header: loopback TCP is reachable by any
// local process, so the address alone is not a credential.
package daemon

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/foldersync"
	"github.com/AnoRebel/halyard/core/pkg/grants"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/themes"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

// Files in the state directory.
const (
	TokenFile = "daemon.token" // 0600, random per daemon start
	InfoFile  = "daemon.json"  // where the running daemon listens
)

// Info tells clients where the daemon is.
type Info struct {
	Network string `json:"network"` // unix | tcp
	Address string `json:"address"`
	PID     int    `json:"pid"`
}

// DefaultEndpoint returns the default listen endpoint for stateDir:
// "unix:<state>/daemon.sock" on Unix, "tcp:127.0.0.1:47476" on Windows.
func DefaultEndpoint(stateDir string) string {
	if runtime.GOOS == "windows" {
		return "tcp:127.0.0.1:47476"
	}
	return "unix:" + filepath.Join(stateDir, "daemon.sock")
}

// ErrRemoteBind is returned for a non-loopback TCP address without opt-in.
var ErrRemoteBind = errors.New("refusing to listen on a non-loopback address: the daemon API controls this device; pass --unsafe-allow-remote only behind your own authentication and TLS")

// Listen opens endpoint ("unix:PATH" or "tcp:HOST:PORT").
func Listen(endpoint string, allowRemote bool) (net.Listener, Info, error) {
	network, addr, ok := strings.Cut(endpoint, ":")
	if !ok || (network != "unix" && network != "tcp") {
		return nil, Info{}, fmt.Errorf("endpoint %q: want unix:PATH or tcp:HOST:PORT", endpoint)
	}
	if network == "tcp" && !allowRemote {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, Info{}, err
		}
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, Info{}, ErrRemoteBind
		}
	}
	if network == "unix" {
		os.Remove(addr) // stale socket from a crashed daemon
	}
	ln, err := net.Listen(network, addr)
	if err != nil {
		return nil, Info{}, err
	}
	if network == "unix" {
		if err := os.Chmod(addr, 0o600); err != nil {
			ln.Close()
			return nil, Info{}, err
		}
	}
	return ln, Info{Network: network, Address: ln.Addr().String(), PID: os.Getpid()}, nil
}

// Serve runs the API on ln until ctx is done. It writes the token and info
// files into the engine's state directory and removes them on return.
func Serve(ctx context.Context, e *engine.Engine, ln net.Listener, info Info) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	token := hex.EncodeToString(b)
	state := e.StateDir()
	if err := os.WriteFile(filepath.Join(state, TokenFile), []byte(token+"\n"), 0o600); err != nil {
		return err
	}
	ib, _ := json.Marshal(info)
	if err := os.WriteFile(filepath.Join(state, InfoFile), ib, 0o600); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(state, InfoFile))
	defer os.Remove(filepath.Join(state, TokenFile))

	an := &anons{}
	defer an.closeAll()
	srv := &http.Server{
		Handler:           handler(e, token, an),
		ReadHeaderTimeout: 10 * time.Second,
		// Requests end with the daemon, so event streams don't hold up Shutdown.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Routes lists every API route (method and pattern); the OpenAPI check in
// CI compares the spec against it.
var Routes = []string{
	"GET /v1/version",
	"GET /v1/sessions",
	"POST /v1/sessions",
	"DELETE /v1/sessions",
	"GET /v1/sessions/{id}",
	"PATCH /v1/sessions/{id}",
	"DELETE /v1/sessions/{id}",
	"GET /v1/sessions/{id}/files",
	"GET /v1/sessions/{id}/files/{file}/zip",
	"POST /v1/sessions/{id}/fetch",
	"POST /v1/sessions/{id}/pause",
	"POST /v1/sessions/{id}/resume",
	"POST /v1/sessions/{id}/cancel",
	"GET /v1/peers",
	"POST /v1/peers/{id}/test",
	"GET /v1/peers/{id}/history",
	"DELETE /v1/peers/{id}",
	"GET /v1/events",
	"GET /v1/limits",
	"PUT /v1/limits",
	"GET /v1/receive",
	"PUT /v1/receive",
	"GET /v1/requests",
	"POST /v1/requests/{id}/accept",
	"POST /v1/requests/{id}/decline",
	"POST /v1/pair/tickets",
	"POST /v1/pair",
	"GET /v1/server",
	"PUT /v1/server",
	"POST /v1/codes/join",
	"GET /v1/visibility",
	"POST /v1/visibility",
	"POST /v1/drops/receive",
	"GET /v1/drops/receive/{id}",
	"DELETE /v1/drops/receive/{id}",
	"GET /v1/grants",
	"POST /v1/grants",
	"PATCH /v1/grants/{id}",
	"DELETE /v1/grants/{id}",
	"POST /v1/remote",
	"GET /v1/sync",
	"POST /v1/sync",
	"PATCH /v1/sync/{id}",
	"GET /v1/sync/{id}/folders",
	"DELETE /v1/sync/{id}",
	"POST /v1/sync/{id}/run",
	"GET /v1/themes",
	"PUT /v1/themes/settings",
	"PUT /v1/themes/active",
	"PUT /v1/themes/{id}",
	"DELETE /v1/themes/{id}",
	"GET /v1/plugins",
	"POST /v1/plugins",
	"POST /v1/plugins/{name}/update",
	"POST /v1/plugins/{name}/approve",
	"PATCH /v1/plugins/{name}",
	"DELETE /v1/plugins/{name}",
	"GET /v1/stats",
	"PUT /v1/stats/settings",
	"DELETE /v1/stats",
}

// Stats is the device's statistics: its opt-ins, the totals and every
// recorded run, oldest first.
type Stats struct {
	Settings stats.Settings `json:"settings"`
	Totals   stats.Totals   `json:"totals"`
	Rows     []stats.Row    `json:"rows"`
}

// Handler returns the API handler; every request needs token.
func Handler(e *engine.Engine, token string) http.Handler { return handler(e, token, &anons{}) }

func handler(e *engine.Engine, token string, an *anons) http.Handler {
	mux := http.NewServeMux()
	sessions := func() []engine.SessionInfo {
		out := []engine.SessionInfo{}
		for _, en := range an.engines(e) {
			out = append(out, en.Sessions()...)
		}
		return out
	}
	// owner is the engine running session id (the main one if none does).
	owner := func(id string) *engine.Engine {
		for _, en := range an.engines(e) {
			for _, s := range en.Sessions() {
				if s.ID == id {
					return en
				}
			}
		}
		return e
	}
	find := func(id string) (engine.SessionInfo, bool) {
		for _, s := range sessions() {
			if s.ID == id {
				return s, true
			}
		}
		return engine.SessionInfo{}, false
	}
	fetches := &dropFetches{m: map[string]*DropReceive{}, cancel: map[string]context.CancelFunc{}}
	h := map[string]http.HandlerFunc{
		// Receive a link drop into the receive folder in the background; poll
		// GET /v1/drops/receive/{id} for progress and the result.
		"POST /v1/drops/receive": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Link      string `json:"link"`
				Anonymous bool   `json:"anonymous"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			if _, _, err := rendezvous.ParseDropLink(req.Link); err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			en, done := e, func() {}
			if req.Anonymous { // a throwaway identity, closed with all it kept once the fetch ends
				ae, err := engine.New(engine.Config{Anonymous: true})
				if err != nil {
					writeJSON(w, 500, apiError{err.Error()})
					return
				}
				en, done = ae, func() { ae.Close() }
			}
			writeJSON(w, 202, fetches.start(en, e.ReceiveSettings().Dest, req.Link, done))
		},
		"GET /v1/drops/receive/{id}": func(w http.ResponseWriter, r *http.Request) {
			if d, ok := fetches.get(r.PathValue("id")); ok {
				writeJSON(w, 200, d)
				return
			}
			writeJSON(w, 404, apiError{"no such drop receive"})
		},
		// Stop a drop receive; it then reports done and canceled. What it got
		// stays, so opening the link again resumes it.
		"DELETE /v1/drops/receive/{id}": func(w http.ResponseWriter, r *http.Request) {
			if !fetches.stop(r.PathValue("id")) {
				writeJSON(w, 404, apiError{"no such drop receive running"})
				return
			}
			w.WriteHeader(204)
		},
		"GET /v1/version": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, About{Version: version.Version, Capabilities: engine.Capabilities()})
		},
		"GET /v1/peers": func(w http.ResponseWriter, r *http.Request) {
			var o engine.PeersOptions
			if s := r.URL.Query().Get("source"); s != "" {
				o.Sources = strings.Split(s, ",")
			}
			q := r.URL.Query()
			latency, speed := q.Get("latency") != "0", q.Get("speed") == "1"
			ps, err := e.Peers(r.Context(), o)
			if err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			out := []engine.PeerConnections{}
			for _, v := range ps {
				pc, _ := e.WithConnections(r.Context(), v, "", latency, speed) // no connection named: no error
				out = append(out, pc)
			}
			writeJSON(w, 200, map[string]any{"peers": out})
		},
		"POST /v1/peers/{id}/test": func(w http.ResponseWriter, r *http.Request) {
			req := struct {
				Connection string `json:"connection"`
				Speed      *bool  `json:"speed"`
			}{}
			if r.ContentLength != 0 {
				if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
					writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
					return
				}
			}
			res, err := e.Measure(r.Context(), r.PathValue("id"), req.Connection, req.Speed == nil || *req.Speed)
			switch {
			case errors.Is(err, peers.ErrNotFound):
				writeJSON(w, 404, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 400, apiError{err.Error()})
			default:
				writeJSON(w, 200, map[string]any{"results": res})
			}
		},
		"GET /v1/peers/{id}/history": func(w http.ResponseWriter, r *http.Request) {
			h, err := e.History(r.PathValue("id"))
			switch {
			case errors.Is(err, peers.ErrNotFound):
				writeJSON(w, 404, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 400, apiError{err.Error()})
			default:
				if h == nil {
					h = []engine.HistoryEntry{}
				}
				writeJSON(w, 200, map[string]any{"history": h})
			}
		},
		// Unpairs: revokes the device's grants, removes its sync pairs and history.
		"DELETE /v1/peers/{id}": func(w http.ResponseWriter, r *http.Request) {
			switch err := e.RemovePeer(r.PathValue("id")); {
			case errors.Is(err, peers.ErrNotFound):
				writeJSON(w, 404, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 400, apiError{err.Error()})
			default:
				w.WriteHeader(204)
			}
		},
		"GET /v1/sessions": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, map[string]any{"sessions": sessions()})
		},
		"POST /v1/sessions": func(w http.ResponseWriter, r *http.Request) {
			var req engine.SendRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20+4096)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			// The daemon outlives the request: sessions use its own context.
			info, err := e.Send(context.WithoutCancel(r.Context()), req)
			if err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			writeJSON(w, 201, info)
		},
		"GET /v1/sessions/{id}": func(w http.ResponseWriter, r *http.Request) {
			if s, ok := find(r.PathValue("id")); ok {
				writeJSON(w, 200, s)
				return
			}
			writeJSON(w, 404, apiError{"no such session"})
		},
		// Clear completed and declined sessions from the list.
		"DELETE /v1/sessions": func(w http.ResponseWriter, r *http.Request) {
			for _, en := range an.engines(e) {
				en.Forget()
			}
			w.WriteHeader(204)
		},
		"DELETE /v1/sessions/{id}": func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			if _, ok := find(id); !ok {
				writeJSON(w, 404, apiError{"no such session"})
				return
			}
			if err := owner(id).Forget(id); err != nil {
				writeJSON(w, 409, apiError{err.Error()})
				return
			}
			w.WriteHeader(204)
		},
		"GET /v1/sessions/{id}/files": func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			fs, err := owner(id).Files(id)
			if err != nil {
				writeJSON(w, 404, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"files": fs})
		},
		"GET /v1/sessions/{id}/files/{file}/zip": func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			n, err := strconv.Atoi(r.PathValue("file"))
			if err != nil {
				writeJSON(w, 400, apiError{"the file is a number from the session's files"})
				return
			}
			fs, err := owner(id).LookInside(r.Context(), id, n)
			if err != nil {
				writeChoiceError(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"files": fs})
		},
		"POST /v1/sessions/{id}/fetch": func(w http.ResponseWriter, r *http.Request) {
			c, ok := readChoice(w, r)
			if !ok {
				return
			}
			id := r.PathValue("id")
			if err := owner(id).FetchMore(r.Context(), id, c); err != nil {
				writeChoiceError(w, err)
				return
			}
			w.WriteHeader(202)
		},
		"PATCH /v1/sessions/{id}": func(w http.ResponseWriter, r *http.Request) {
			var p struct {
				Priority string `json:"priority"`
				Top      bool   `json:"top"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			id := r.PathValue("id")
			if _, ok := find(id); !ok {
				writeJSON(w, 404, apiError{"no such session"})
				return
			}
			var err error
			if p.Priority != "" {
				err = owner(id).SetPriority(id, p.Priority)
			}
			if err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			if p.Top {
				if err := owner(id).MoveToTop(id); err != nil {
					writeJSON(w, 409, apiError{err.Error()})
					return
				}
			}
			s, _ := find(id)
			writeJSON(w, 200, s)
		},
		"GET /v1/limits": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, e.TransferLimits())
		},
		"PUT /v1/limits": func(w http.ResponseWriter, r *http.Request) {
			l := e.TransferLimits() // fields the body leaves out keep their value
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&l); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			if err := e.SetTransferLimits(l); err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, e.TransferLimits())
		},
		"POST /v1/sessions/{id}/pause": func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			if err := owner(id).Pause(id); err != nil {
				writeJSON(w, 409, apiError{err.Error()})
				return
			}
			s, _ := find(id)
			writeJSON(w, 200, s)
		},
		"POST /v1/sessions/{id}/cancel": func(w http.ResponseWriter, r *http.Request) {
			if err := owner(r.PathValue("id")).Cancel(r.PathValue("id")); err != nil {
				writeJSON(w, 404, apiError{err.Error()})
				return
			}
			w.WriteHeader(204)
		},
		"GET /v1/receive": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, e.ReceiveSettings())
		},
		"PUT /v1/receive": func(w http.ResponseWriter, r *http.Request) {
			s := e.ReceiveSettings() // fields the body leaves out keep their value
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&s); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			if err := e.SetReceiveSettings(s); err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, e.ReceiveSettings())
		},
		"GET /v1/requests": func(w http.ResponseWriter, r *http.Request) {
			out := []engine.Request{}
			for _, en := range an.engines(e) {
				out = append(out, en.Requests()...)
			}
			writeJSON(w, 200, map[string]any{"requests": out})
		},
		"POST /v1/requests/{id}/accept":  answer(an, e, true),
		"POST /v1/requests/{id}/decline": answer(an, e, false),
		// A one-time pairing ticket for this device; it is answered while the
		// daemon receives.
		"POST /v1/pair/tickets": func(w http.ResponseWriter, r *http.Request) {
			req := struct {
				Name       string `json:"name"`
				TTLSeconds int    `json:"ttl_seconds"`
			}{TTLSeconds: 600}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			if req.TTLSeconds < 1 || req.TTLSeconds > 3600 {
				writeJSON(w, 400, apiError{"ttl_seconds must be between 1 and 3600"})
				return
			}
			it, err := e.IssueTicket(e.PeerPort(), req.Name, time.Duration(req.TTLSeconds)*time.Second)
			if err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			writeJSON(w, 201, it)
		},
		"POST /v1/pair": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Ticket string `json:"ticket"`
				Name   string `json:"name"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			p, err := e.PairTicket(r.Context(), req.Ticket, req.Name)
			if err != nil {
				writeJSON(w, 400, apiError{"pairing failed: " + err.Error()})
				return
			}
			writeJSON(w, 200, p)
		},
		"GET /v1/grants": func(w http.ResponseWriter, r *http.Request) {
			gs, err := Grants(e)
			if err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"grants": gs})
		},
		"POST /v1/grants": func(w http.ResponseWriter, r *http.Request) {
			var req GrantRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || req.Peer == "" || req.Root == "" {
				writeJSON(w, 400, apiError{"a JSON body with peer and root is required"})
				return
			}
			p, err := e.Paired().Find(req.Peer)
			if err != nil {
				writeJSON(w, 404, apiError{err.Error()})
				return
			}
			g, err := e.Grants().Add(grants.Grant{Peer: p.ID, Root: req.Root, Write: req.Write, Expires: req.Expires})
			if err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			writeJSON(w, 201, grantView(e, g))
		},
		"PATCH /v1/grants/{id}": func(w http.ResponseWriter, r *http.Request) {
			var req GrantRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"a JSON body with write and expires is required"})
				return
			}
			g, err := e.Grants().Edit(r.PathValue("id"), req.Write, req.Expires)
			grantReply(w, e, g, err)
		},
		// Revoke: the device is refused from its next request on.
		"DELETE /v1/grants/{id}": func(w http.ResponseWriter, r *http.Request) {
			g, err := e.Grants().Revoke(r.PathValue("id"))
			grantReply(w, e, g, err)
		},
		"GET /v1/sync": func(w http.ResponseWriter, r *http.Request) {
			ps, err := Syncs(e.Syncs(), e.Paired())
			if err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"pairs": ps})
		},
		"POST /v1/sync": func(w http.ResponseWriter, r *http.Request) {
			var req SyncRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil || req.Peer == "" || req.Root == "" {
				writeJSON(w, 400, apiError{"a JSON body with peer and root is required"})
				return
			}
			p, err := AddSync(e.Syncs(), e.Paired(), req)
			if err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			e.SyncsChanged()
			writeJSON(w, 201, syncView(e.Paired(), p))
		},
		"PATCH /v1/sync/{id}": func(w http.ResponseWriter, r *http.Request) {
			var req SyncEdit
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"a JSON body with enabled, policy or skip is required"})
				return
			}
			p, err := EditSync(e.Syncs(), r.PathValue("id"), req)
			switch {
			case errors.Is(err, foldersync.ErrNotFound):
				writeJSON(w, 404, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 400, apiError{err.Error()})
			default:
				e.SyncsChanged()
				writeJSON(w, 200, syncView(e.Paired(), p))
			}
		},
		"GET /v1/sync/{id}/folders": func(w http.ResponseWriter, r *http.Request) {
			l, err := e.Syncs().Folders(r.PathValue("id"))
			switch {
			case errors.Is(err, foldersync.ErrNotFound):
				writeJSON(w, 404, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 500, apiError{err.Error()})
			default:
				writeJSON(w, 200, SyncFolders{l})
			}
		},
		// Stops syncing; the folder's files stay.
		"DELETE /v1/sync/{id}": func(w http.ResponseWriter, r *http.Request) {
			if err := e.Syncs().Remove(r.PathValue("id")); errors.Is(err, foldersync.ErrNotFound) {
				writeJSON(w, 404, apiError{err.Error()})
				return
			} else if err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			e.SyncsChanged()
			w.WriteHeader(204)
		},
		"POST /v1/sync/{id}/run": func(w http.ResponseWriter, r *http.Request) {
			var req engine.SyncOptions
			if r.ContentLength != 0 {
				if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
					writeJSON(w, 400, apiError{"bad JSON body"})
					return
				}
			}
			res, err := e.SyncNow(r.Context(), r.PathValue("id"), req)
			switch {
			case errors.Is(err, foldersync.ErrNotFound):
				writeJSON(w, 404, apiError{err.Error()})
			case errors.Is(err, engine.ErrUnreachable):
				writeJSON(w, 502, apiError{err.Error()})
			case errors.Is(err, remotefs.ErrBusy):
				writeJSON(w, 409, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 400, apiError{err.Error()})
			default:
				writeJSON(w, 200, res)
			}
		},
		"GET /v1/themes": func(w http.ResponseWriter, r *http.Request) {
			set, doc, err := e.Themes().Get()
			if err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, ThemesView{Settings: set, Doc: doc})
		},
		"PUT /v1/themes/settings": func(w http.ResponseWriter, r *http.Request) {
			var req themes.Settings
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"a JSON body with sync and sync_active is required"})
				return
			}
			if err := e.Themes().SetSettings(req); err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			e.ThemesChanged()
			writeJSON(w, 200, req)
		},
		"PUT /v1/themes/active": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				ID string `json:"id"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"a JSON body with id is required"})
				return
			}
			if err := e.Themes().SetActive(req.ID); err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			e.ThemesChanged()
			w.WriteHeader(204)
		},
		"PUT /v1/themes/{id}": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, themes.MaxSize+1024)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"a JSON body with data is required"})
				return
			}
			t, err := e.Themes().Put(r.PathValue("id"), req.Data, false)
			if err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			e.ThemesChanged()
			writeJSON(w, 200, t)
		},
		"GET /v1/plugins": func(w http.ResponseWriter, r *http.Request) {
			ins, err := e.Plugins().Store.List()
			if err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, PluginList{Plugins: ins})
		},
		"POST /v1/plugins": pluginDir(func(r *http.Request, dir string) (plugin.Info, error) {
			return e.Plugins().Install(dir)
		}),
		"POST /v1/plugins/{name}/update": pluginDir(func(r *http.Request, dir string) (plugin.Info, error) {
			in, err := e.Plugins().Update(r.Context(), dir)
			if err == nil && in.Name != r.PathValue("name") {
				err = fmt.Errorf("the package in %s is %s, not %s", dir, in.Name, r.PathValue("name"))
			}
			return in, err
		}),
		"POST /v1/plugins/{name}/approve": func(w http.ResponseWriter, r *http.Request) {
			in, err := e.Plugins().Approve(context.WithoutCancel(r.Context()), r.PathValue("name"))
			pluginResult(w, in, err)
		},
		"PATCH /v1/plugins/{name}": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Enabled *bool `json:"enabled"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || req.Enabled == nil {
				writeJSON(w, 400, apiError{"a JSON body with enabled is required"})
				return
			}
			in, err := e.Plugins().Set(context.WithoutCancel(r.Context()), r.PathValue("name"), *req.Enabled)
			pluginResult(w, in, err)
		},
		"DELETE /v1/plugins/{name}": func(w http.ResponseWriter, r *http.Request) {
			if err := e.Plugins().Remove(r.Context(), r.PathValue("name")); err != nil {
				writeJSON(w, pluginStatus(err), apiError{err.Error()})
				return
			}
			w.WriteHeader(204)
		},
		// Deleted themes stay as tombstones, so the deletion reaches other devices.
		"DELETE /v1/themes/{id}": func(w http.ResponseWriter, r *http.Request) {
			if _, err := e.Themes().Put(r.PathValue("id"), nil, true); err != nil {
				writeJSON(w, 400, apiError{err.Error()})
				return
			}
			e.ThemesChanged()
			w.WriteHeader(204)
		},
		// One operation on another device's shared folder (remotefs.Request);
		// local paths are on this device.
		"POST /v1/remote": func(w http.ResponseWriter, r *http.Request) {
			var req RemoteRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil || req.Peer == "" || req.Op == "" {
				writeJSON(w, 400, apiError{"a JSON body with peer and op is required"})
				return
			}
			mode := secure.ModeE2E
			if req.Mode != "" {
				m, err := secure.ParseMode(req.Mode)
				if err != nil {
					writeJSON(w, 400, apiError{err.Error()})
					return
				}
				mode = m
			}
			c, err := e.OpenRemote(r.Context(), req.Peer, req.Addr, mode)
			if err != nil {
				writeJSON(w, 502, apiError{err.Error()})
				return
			}
			defer c.Close()
			res, err := remotefs.Do(c, req.Request)
			switch {
			case errors.Is(err, remotefs.ErrDenied), errors.Is(err, grants.ErrRevoked), errors.Is(err, grants.ErrExpired):
				writeJSON(w, 403, apiError{err.Error()})
			case errors.Is(err, remotefs.ErrNotFound):
				writeJSON(w, 404, apiError{err.Error()})
			case errors.Is(err, remotefs.ErrExists):
				writeJSON(w, 409, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 400, apiError{err.Error()})
			default:
				writeJSON(w, 200, res)
			}
		},
		"GET /v1/visibility": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, e.Visibility())
		},
		// Show a hidden device for a while (seconds, at most a day); 0 hides
		// it again.
		"POST /v1/visibility": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Seconds int `json:"seconds"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || req.Seconds < 0 || req.Seconds > 86400 {
				writeJSON(w, 400, apiError{"a JSON body with seconds between 0 and 86400 is required"})
				return
			}
			writeJSON(w, 200, e.ShowFor(time.Duration(req.Seconds)*time.Second))
		},
		"GET /v1/server": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, Server{URL: e.ServerURL()})
		},
		// Connect to a rendezvous server now (once: an engine keeps its
		// server); the receive loop starts listening through it too.
		"PUT /v1/server": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				URL   string `json:"url"`
				Token string `json:"token"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || req.URL == "" {
				writeJSON(w, 400, apiError{"a JSON body with url is required"})
				return
			}
			if e.ServerURL() == req.URL {
				writeJSON(w, 200, Server{URL: req.URL})
				return
			}
			var set *engine.ServerSetError
			switch err := e.UseRendezvous(r.Context(), req.URL, req.Token); {
			case errors.As(err, &set):
				writeJSON(w, 409, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 502, apiError{"cannot connect to the server: " + err.Error()})
			default:
				writeJSON(w, 200, Server{URL: req.URL})
			}
		},
		// Use a one-shot code another device shows (SLOT-NNNN-NNNN): the
		// device is trusted for this run, and what it sends waits for an
		// answer (Requests).
		"POST /v1/codes/join": func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Code      string `json:"code"`
				Anonymous bool   `json:"anonymous"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			if req.Anonymous {
				p, err := joinAnonymous(r.Context(), an, e, req.Code)
				switch {
				case errors.Is(err, engine.ErrCodeNeedsServer):
					writeJSON(w, 409, apiError{err.Error()})
				case err != nil:
					writeJSON(w, 400, apiError{err.Error()})
				default:
					writeJSON(w, 200, p)
				}
				return
			}
			p, err := e.JoinCode(r.Context(), req.Code)
			switch {
			case errors.Is(err, engine.ErrCodeNeedsServer):
				writeJSON(w, 409, apiError{err.Error()})
			case err != nil:
				writeJSON(w, 400, apiError{err.Error()})
			default:
				writeJSON(w, 200, p)
			}
		},
		// A stream of session events, one JSON object per line, until the
		// client hangs up or the daemon stops.
		"GET /v1/events": func(w http.ResponseWriter, r *http.Request) {
			ch, stop := e.Events(256)
			defer stop()
			ach, astop := an.bus.Subscribe(256) // anonymous engines'
			defer astop()
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(200)
			flush := func() {
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			}
			flush()
			enc := json.NewEncoder(w)
			for {
				select {
				case <-r.Context().Done():
					return
				case ev, ok := <-ch:
					if !ok || enc.Encode(ev) != nil {
						return
					}
					flush()
				case ev := <-ach:
					if enc.Encode(ev) != nil {
						return
					}
					flush()
				}
			}
		},
		"GET /v1/stats": func(w http.ResponseWriter, r *http.Request) {
			s, err := e.StatsSettings()
			rows, err2 := e.Stats()
			if err = errors.Join(err, err2); err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, Stats{Settings: s, Totals: stats.Sum(rows), Rows: rows})
		},
		"PUT /v1/stats/settings": func(w http.ResponseWriter, r *http.Request) {
			var s stats.Settings
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&s); err != nil {
				writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
				return
			}
			if err := e.SetStatsSettings(s); err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, s)
		},
		"DELETE /v1/stats": func(w http.ResponseWriter, r *http.Request) {
			if err := e.ClearStats(); err != nil {
				writeJSON(w, 500, apiError{err.Error()})
				return
			}
			w.WriteHeader(204)
		},
		"POST /v1/sessions/{id}/resume": func(w http.ResponseWriter, r *http.Request) {
			info, err := owner(r.PathValue("id")).Resume(context.WithoutCancel(r.Context()), r.PathValue("id"))
			if err != nil {
				writeJSON(w, 409, apiError{err.Error()})
				return
			}
			writeJSON(w, 200, info)
		},
	}
	for _, route := range Routes {
		mux.HandleFunc(route, h[route])
	}
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			writeJSON(w, 401, apiError{"missing or invalid API token (see " + TokenFile + " in the state directory)"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// readChoice reads a choice of files; an empty body is an empty choice.
func readChoice(w http.ResponseWriter, r *http.Request) (c transfer.Choice, ok bool) {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, 400, apiError{"invalid JSON body: " + err.Error()})
		return c, false
	}
	return c, true
}

func writeChoiceError(w http.ResponseWriter, err error) {
	code := 409
	switch {
	case errors.Is(err, engine.ErrNoRequest):
		code = 404
	case errors.Is(err, zipview.ErrPassword):
		code = 422
	}
	writeJSON(w, code, apiError{err.Error()})
}

func answer(an *anons, e *engine.Engine, accept bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c transfer.Choice
		if accept {
			var ok bool
			if c, ok = readChoice(w, r); !ok {
				return
			}
		}
		var err error
		for _, en := range an.engines(e) {
			if c.Empty() {
				err = en.Answer(r.PathValue("id"), accept)
			} else {
				err = en.AnswerChoice(r.Context(), r.PathValue("id"), c)
			}
			if !errors.Is(err, engine.ErrNoRequest) {
				break
			}
		}
		if err != nil {
			writeChoiceError(w, err)
			return
		}
		w.WriteHeader(204)
	}
}

// Receive accepts transfers for the API's host (the daemon, the desktop
// app) until ctx is done: on the LAN and overlays at the peer port, and
// through the rendezvous server when the engine uses one. ReceiveSettings
// say where files go and when to ask (Requests).
func Receive(ctx context.Context, e *engine.Engine) error {
	ln, err := e.Listen(ctx, fmt.Sprintf("lan:0.0.0.0:%d", e.PeerPort()))
	if err != nil {
		return fmt.Errorf("cannot receive on port %d: %w", e.PeerPort(), err)
	}
	if stop, err := e.Announce(ln); err == nil {
		defer stop()
	}
	o := engine.ReceiveOptions{UseSettings: true, Collision: journal.CollisionRename}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go e.AutoSync(ctx, engine.AutoSyncOptions{}) // folder sync pairs, kept in step
	errc := make(chan error, 2)
	go func() { errc <- e.ReceiveOn(ctx, []net.Listener{ln}, o) }()
	go func() { // through the server too, as soon as the engine has one
		select {
		case <-ctx.Done():
			errc <- nil
			return
		case <-e.ServerReady():
		}
		lns, err := e.ServerListeners(ctx)
		if err != nil {
			errc <- err
			return
		}
		errc <- e.ReceiveOn(ctx, lns, o)
	}()
	err = <-errc
	cancel()
	if err2 := <-errc; err == nil {
		err = err2
	}
	return err
}

// Server is the rendezvous server the engine uses ("" for none).
type Server struct {
	URL string `json:"url"`
}

// DropReceive is a link drop being received into the receive folder.
type DropReceive struct {
	ID      string               `json:"id"`
	Got     int64                `json:"got"`   // bytes downloaded
	Total   int64                `json:"total"` // -1 until known
	Done    bool                 `json:"done"`
	Error   string               `json:"error,omitempty"`
	Session string               `json:"session,omitempty"`
	From    string               `json:"from,omitempty"` // the sender's device ID
	Dest    string               `json:"dest"`
	Paths   []string             `json:"paths,omitempty"` // relative to dest
	Text    *manifest.InlineText `json:"text,omitempty"`
	// Canceled: stopped with DELETE; what it got so far is kept, and opening
	// the link again resumes it.
	Canceled bool `json:"canceled,omitempty"`
}

type dropFetches struct {
	mu     sync.Mutex
	m      map[string]*DropReceive
	cancel map[string]context.CancelFunc // the fetches still running
}

func (f *dropFetches) start(e *engine.Engine, dest, link string, done func()) DropReceive {
	d := &DropReceive{ID: rand.Text(), Total: -1, Dest: dest}
	ctx, cancel := context.WithCancel(context.Background())
	f.mu.Lock()
	f.m[d.ID] = d
	f.cancel[d.ID] = cancel
	snap := *d
	f.mu.Unlock()
	go func() {
		defer cancel()
		err := os.MkdirAll(dest, 0o755)
		var res *transfer.Result
		if err == nil {
			res, err = e.ReceiveDrop(ctx, engine.DropFetch{Ref: link, Dest: dest,
				Collision: journal.CollisionRename, Progress: func(got, total int64) {
					f.mu.Lock()
					d.Got, d.Total = got, total
					f.mu.Unlock()
				}})
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.cancel, d.ID)
		d.Done = true
		if ctx.Err() != nil {
			d.Canceled = true
		} else if err != nil {
			d.Error = err.Error()
		}
		if res != nil {
			d.Session, d.Paths, d.Text = res.SessionID, res.Paths, res.Text
			d.From = res.Manifest.Sender.ID
		}
		done()
		time.AfterFunc(time.Hour, func() { f.mu.Lock(); delete(f.m, d.ID); f.mu.Unlock() })
	}()
	return snap
}

// stop cancels a running fetch; it reports false for an unknown or finished one.
func (f *dropFetches) stop(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.cancel[id]
	if ok {
		c()
	}
	return ok
}

func (f *dropFetches) get(id string) (DropReceive, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.m[id]
	if !ok {
		return DropReceive{}, false
	}
	return *d, true
}

// GrantRequest adds (peer, root) or edits (write, expires) a grant.
type GrantRequest struct {
	Peer    string     `json:"peer,omitempty"` // name or device ID
	Root    string     `json:"root,omitempty"` // absolute folder
	Write   bool       `json:"write,omitempty"`
	Expires *time.Time `json:"expires,omitempty"` // none: never expires
}

// GrantInfo is a grant with its state and the device's name.
type GrantInfo struct {
	grants.Grant
	Name     string `json:"name"`  // what the other device sees
	State    string `json:"state"` // active, expired, revoked, pending
	PeerName string `json:"peer_name,omitempty"`
}

func grantView(e *engine.Engine, g grants.Grant) GrantInfo {
	v := GrantInfo{Grant: g, Name: g.Name(), State: g.State(time.Now())}
	if p, err := e.Paired().Find(g.Peer); err == nil && g.Peer != "" {
		v.PeerName = p.Name
	}
	return v
}

// Grants lists this device's grants for display.
func Grants(e *engine.Engine) ([]GrantInfo, error) {
	gs, err := e.Grants().List()
	out := make([]GrantInfo, 0, len(gs))
	for _, g := range gs {
		out = append(out, grantView(e, g))
	}
	return out, err
}

func grantReply(w http.ResponseWriter, e *engine.Engine, g grants.Grant, err error) {
	switch {
	case errors.Is(err, grants.ErrNotFound):
		writeJSON(w, 404, apiError{err.Error()})
	case err != nil:
		writeJSON(w, 409, apiError{err.Error()})
	default:
		writeJSON(w, 200, grantView(e, g))
	}
}

// SyncRequest adds a sync pair: this device's folder Root with the paired
// device Peer (name or ID). ID: the other device's pair ID, to join it.
type SyncRequest struct {
	ID      string   `json:"id,omitempty"`
	Peer    string   `json:"peer"`
	Root    string   `json:"root"`
	Policy  string   `json:"policy,omitempty"`
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
	Paused  bool     `json:"paused,omitempty"` // add it turned off
}

// SyncEdit turns a pair on or off, or changes its conflict policy or the
// folders inside it that this device leaves out (nil: as they are).
type SyncEdit struct {
	Enabled *bool     `json:"enabled,omitempty"`
	Policy  string    `json:"policy,omitempty"`
	Skip    *[]string `json:"skip,omitempty"`
}

// SyncFolders is GET /v1/sync/{id}/folders.
type SyncFolders struct {
	Folders []foldersync.Folder `json:"folders"`
}

// SyncInfo is a sync pair for display.
type SyncInfo struct {
	foldersync.Pair
	PeerName string `json:"peer_name,omitempty"`
}

func syncView(ps *peers.Store, p foldersync.Pair) SyncInfo {
	v := SyncInfo{Pair: p}
	if d, err := ps.Find(p.Peer); err == nil {
		v.PeerName = d.Name
	}
	return v
}

// Syncs lists the sync pairs for display.
func Syncs(s *foldersync.Store, ps *peers.Store) ([]SyncInfo, error) {
	l, err := s.List()
	out := make([]SyncInfo, 0, len(l))
	for _, p := range l {
		out = append(out, syncView(ps, p))
	}
	return out, err
}

// AddSync adds a pair with a paired device (only paired: a code contact
// can't sync).
func AddSync(s *foldersync.Store, ps *peers.Store, req SyncRequest) (foldersync.Pair, error) {
	d, err := ps.Find(req.Peer)
	if err != nil {
		return foldersync.Pair{}, err
	}
	if _, ok := ps.ByKey(d.Key); !ok {
		return foldersync.Pair{}, fmt.Errorf("%s isn't paired: pair first (halyard pair)", req.Peer)
	}
	return s.Add(foldersync.Pair{ID: req.ID, Peer: d.ID, Root: req.Root, Policy: req.Policy,
		Include: req.Include, Exclude: req.Exclude, Enabled: !req.Paused})
}

// EditSync applies a SyncEdit.
func EditSync(s *foldersync.Store, id string, req SyncEdit) (foldersync.Pair, error) {
	if req.Policy != "" && !slices.Contains(foldersync.Policies, req.Policy) {
		return foldersync.Pair{}, fmt.Errorf("unknown policy %q (one of %s)", req.Policy, strings.Join(foldersync.Policies, ", "))
	}
	if req.Skip != nil {
		if _, err := s.SetSkip(id, *req.Skip); err != nil {
			return foldersync.Pair{}, err
		}
	}
	return s.Update(id, func(p *foldersync.Pair) {
		if req.Enabled != nil {
			p.Enabled = *req.Enabled
		}
		if req.Policy != "" {
			p.Policy = req.Policy
		}
	})
}

// ThemesView is the theme store: this device's opt-ins and the themes.
type ThemesView struct {
	Settings themes.Settings `json:"settings"`
	themes.Doc
}

// RemoteRequest is a remote operation on a device (peer name or ID).
type RemoteRequest struct {
	Peer string `json:"peer"`
	Addr string `json:"addr,omitempty"` // pin the connection
	Mode string `json:"mode,omitempty"` // e2e (default) or transport
	remotefs.Request
}

// PluginList is GET /v1/plugins.
type PluginList struct {
	Plugins []plugin.Info `json:"plugins"`
}

// pluginDir handles a request whose body names a plugin package folder.
func pluginDir(do func(*http.Request, string) (plugin.Info, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Dir string `json:"dir"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || !filepath.IsAbs(req.Dir) {
			writeJSON(w, 400, apiError{"a JSON body with dir, an absolute path to the plugin package folder, is required"})
			return
		}
		in, err := do(r.WithContext(context.WithoutCancel(r.Context())), req.Dir)
		pluginResult(w, in, err)
	}
}

func pluginResult(w http.ResponseWriter, in plugin.Info, err error) {
	if err != nil {
		writeJSON(w, pluginStatus(err), apiError{err.Error()})
		return
	}
	writeJSON(w, 200, in)
}

func pluginStatus(err error) int {
	switch {
	case errors.Is(err, plugin.ErrNotInstalled):
		return 404
	case errors.Is(err, plugin.ErrBadSig), errors.Is(err, plugin.ErrTampered), errors.Is(err, plugin.ErrPinned):
		return 422
	}
	return 400
}
