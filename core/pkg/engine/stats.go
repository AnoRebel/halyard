package engine

import (
	"context"
	"errors"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
)

// ErrNoStats: this engine keeps no statistics (an anonymous engine on its
// own).
var ErrNoStats = errors.New("this engine keeps no statistics")

// record adds a finished run to the stats, if they are on: what it moved, not
// what the peers had before it (base).
func (e *Engine) record(i SessionInfo, started time.Time, base map[string]int64) {
	if e.cfg.Stats == nil {
		return
	}
	result := i.State
	switch result {
	case StateCompleted, StateFailed, StateDeclined:
	case StatePartial: // everything that was asked for arrived
		result = StateCompleted
	default:
		return // paused: the run goes on later
	}
	end := time.Now()
	r := stats.Row{Start: started, End: end, Direction: i.Direction, Recipients: 1, DurationMS: end.Sub(started).Milliseconds(),
		Path: i.Path, Mode: i.Mode, Anonymous: i.Anonymous, Result: result}
	if i.Direction == "send" {
		r.Recipients = len(i.Peers)
	}
	for _, p := range i.Peers {
		r.Bytes += max(0, p.Bytes-base[p.ID])
		r.Chunks += p.Chunks
		if r.Path == "" {
			r.Path = p.Path
		}
	}
	e.cfg.Stats.Record(r) // best effort: a full disk must not fail a transfer
}

// recordDrop adds a finished drop upload or download to the stats, if they
// are on. A drop the user cancelled isn't a run.
func (e *Engine) recordDrop(direction string, started time.Time, m *manifest.Manifest, err error) {
	if e.cfg.Stats == nil || errors.Is(err, context.Canceled) {
		return
	}
	end := time.Now()
	r := stats.Row{Start: started, End: end, Direction: direction, Recipients: 1, DurationMS: end.Sub(started).Milliseconds(),
		Path: "drop", Mode: "e2e", Anonymous: e.cfg.Anonymous, Result: StateCompleted}
	switch {
	case errors.Is(err, transfer.ErrDeclined):
		r.Result = StateDeclined
	case err != nil:
		r.Result = StateFailed
	}
	if m != nil {
		r.Bytes, r.Chunks = m.TotalSize, len(m.Chunks)
		if m.Text != nil { // carried inside the manifest
			r.Bytes += int64(len(m.Text.Data))
		}
	}
	e.cfg.Stats.Record(r)
}

// StatsSettings returns the device's statistics opt-ins.
func (e *Engine) StatsSettings() (stats.Settings, error) {
	if e.cfg.Stats == nil {
		return stats.Settings{}, ErrNoStats
	}
	return stats.LoadSettings(e.cfg.Stats.StateDir)
}

// SetStatsSettings saves the opt-ins. Turning stats off keeps the rows
// already recorded; ClearStats deletes them.
func (e *Engine) SetStatsSettings(s stats.Settings) error {
	if e.cfg.Stats == nil {
		return ErrNoStats
	}
	return stats.SaveSettings(e.cfg.Stats.StateDir, s)
}

// Stats returns the recorded runs, oldest first.
func (e *Engine) Stats() ([]stats.Row, error) {
	if e.cfg.Stats == nil {
		return nil, ErrNoStats
	}
	return e.cfg.Stats.Store.Rows()
}

// ClearStats deletes every recorded run.
func (e *Engine) ClearStats() error {
	if e.cfg.Stats == nil {
		return ErrNoStats
	}
	return e.cfg.Stats.Store.Clear()
}
