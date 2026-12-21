package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/peers"
)

func TestHistoryKeepsTrimsAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	h := openHistory(dir)
	t0 := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	for i := range HistoryLimit + 5 {
		if err := h.add("P", HistoryEntry{At: t0.Add(time.Duration(i) * time.Minute), Connection: "lan", LatencyMs: float64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	h.add("P", HistoryEntry{At: t0.Add(-time.Hour), Connection: "relay", LatencyMs: 90, BytesPerS: 1e6})
	h.add("Q", HistoryEntry{At: t0, Connection: "lan", LatencyMs: 1})

	again := openHistory(dir) // a restart
	got := again.get("P")
	lan := 0
	for _, e := range got {
		if e.Connection == "lan" {
			lan++
		}
	}
	if lan != HistoryLimit || len(got) != HistoryLimit+1 {
		t.Fatalf("kept %d lan of %d entries, want %d lan and the relay one", lan, len(got), HistoryLimit)
	}
	if got[0].Connection != "relay" || got[1].LatencyMs != 5 || got[len(got)-1].LatencyMs != HistoryLimit+4 {
		t.Fatalf("not the newest, oldest first: first %+v, second %+v, last %+v", got[0], got[1], got[len(got)-1])
	}
	if len(again.get("Q")) != 1 {
		t.Fatal("another peer's history was touched")
	}
	if fi, err := os.Stat(filepath.Join(dir, historyFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("history file: %v %v", fi, err)
	}
}

func TestHistoryDamagedFileStartsEmpty(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, historyFile), []byte("{not json"), 0o600)
	h := openHistory(dir)
	if len(h.get("P")) != 0 {
		t.Fatal("read a damaged file")
	}
	if err := h.add("P", HistoryEntry{At: time.Now(), Connection: "lan"}); err != nil || len(openHistory(dir).get("P")) != 1 {
		t.Fatalf("didn't recover: %v", err)
	}
}

func TestRemovePeerDeletesHistory(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	if err := a.hist.add(b.Identity().ID(), HistoryEntry{At: time.Now(), Connection: "lan", LatencyMs: 2}); err != nil {
		t.Fatal(err)
	}
	if h, err := a.History("b"); err != nil || len(h) != 1 {
		t.Fatalf("history before: %v %v", h, err)
	}
	if err := a.RemovePeer("b"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.History("b"); !errors.Is(err, peers.ErrNotFound) {
		t.Fatalf("still paired: %v", err)
	}
	if len(openHistory(a.cfg.StateDir).get(b.Identity().ID())) != 0 {
		t.Fatal("history left on disk after unpairing")
	}
}

func TestMeasurementsLandInHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a, _ := threeWays(t, ctx)
	if _, err := a.Measure(ctx, "b", "manual", false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Measure(ctx, "b", "manual", true); err != nil {
		t.Fatal(err)
	}
	h, err := a.History("b")
	if err != nil || len(h) != 2 {
		t.Fatalf("history: %+v %v", h, err)
	}
	if h[0].Connection != "manual" || h[0].LatencyMs <= 0 || h[0].BytesPerS != 0 {
		t.Fatalf("latency-only entry: %+v", h[0])
	}
	if h[1].LatencyMs <= 0 || h[1].BytesPerS <= 0 { // one entry per test, with both
		t.Fatalf("speed entry: %+v", h[1])
	}
}
