package engine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// HistoryLimit is how many results are kept per paired peer and connection.
const HistoryLimit = 50

const historyFile = "measurements.json"

// HistoryEntry is one kept test result: only when, over which connection,
// and how fast. A latency-only test has no speed.
type HistoryEntry struct {
	At         time.Time `json:"at"`
	Connection string    `json:"connection"`
	LatencyMs  float64   `json:"latencyMs,omitempty"`
	BytesPerS  float64   `json:"bytesPerSecond,omitempty"`
}

// history keeps the latest results by peer ID in measurements.json (0600)
// in the state folder, rewritten whole on each change.
// ponytail: whole-file rewrite per result; a few KB per peer, tests are human-paced.
type history struct {
	mu   sync.Mutex
	path string
	m    map[string][]HistoryEntry
}

type historyDoc struct {
	V     int                       `json:"v"`
	Peers map[string][]HistoryEntry `json:"peers"`
}

// openHistory loads the history in dir. A missing or damaged file starts
// empty: history is a convenience, never a reason not to start.
func openHistory(dir string) *history {
	h := &history{path: filepath.Join(dir, historyFile), m: map[string][]HistoryEntry{}}
	if b, err := os.ReadFile(h.path); err == nil {
		var d historyDoc
		if json.Unmarshal(b, &d) == nil && d.V == 1 && d.Peers != nil {
			h.m = d.Peers
		}
	}
	return h
}

func (h *history) add(peerID string, e HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := append(h.m[peerID], e)
	// Keep the newest HistoryLimit of this connection; others are untouched.
	n := 0
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Connection == e.Connection {
			n++
			if n > HistoryLimit {
				list = slices.Delete(list, i, i+1)
			}
		}
	}
	h.m[peerID] = list
	return h.save()
}

func (h *history) get(peerID string) []HistoryEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := slices.Clone(h.m[peerID])
	slices.SortStableFunc(out, func(a, b HistoryEntry) int { return a.At.Compare(b.At) })
	return out
}

func (h *history) remove(peerID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.m[peerID]; !ok {
		return nil
	}
	delete(h.m, peerID)
	return h.save()
}

func (h *history) save() error {
	b, err := json.Marshal(historyDoc{V: 1, Peers: h.m})
	if err != nil {
		return err
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.path)
}

// History returns the kept test results for the paired peer ref (a name or
// ID prefix), oldest first, across its connections.
func (e *Engine) History(ref string) ([]HistoryEntry, error) {
	p, err := e.peers.Find(ref)
	if err != nil {
		return nil, err
	}
	return e.hist.get(p.ID), nil
}

// RemovePeer unpairs the peer ref. Nothing keeps working for it: its folder
// grants are revoked (kept, so the audit shows them), its sync pairs are
// removed (the folders' files stay), and its test history is deleted. The
// other device isn't told; it can no longer connect as a paired device.
func (e *Engine) RemovePeer(ref string) error {
	p, err := e.peers.Find(ref)
	if err != nil {
		return err
	}
	if err := e.peers.Remove(p.ID); err != nil {
		return err
	}
	var errs []error
	gs, err := e.grants.List()
	errs = append(errs, err)
	for _, g := range gs {
		if g.Peer == p.ID && g.Revoked == nil {
			_, err := e.grants.Revoke(g.ID)
			errs = append(errs, err)
		}
	}
	ps, err := e.syncs.List()
	errs = append(errs, err)
	for _, sp := range ps {
		if sp.Peer == p.ID {
			errs = append(errs, e.syncs.Remove(sp.ID))
		}
	}
	errs = append(errs, e.hist.remove(p.ID))
	return errors.Join(errs...)
}
