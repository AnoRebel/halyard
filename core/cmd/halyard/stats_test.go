package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/stats"
)

// TestStatsCommands: on/off, the view, CSV and JSON export, and clear (which
// needs --yes when not at a terminal) work on the state folder's files.
func TestStatsCommands(t *testing.T) {
	st := t.TempDir()
	if out, _, rc := runCLI(t, st, "stats", "--json"); rc != 0 || !strings.Contains(out, `"enabled": false`) {
		t.Fatalf("stats while off: %d %s", rc, out)
	}
	if _, errOut, rc := runCLI(t, st, "stats", "on", "--include-anonymous"); rc != 0 {
		t.Fatalf("stats on: %d %s", rc, errOut)
	}
	if s, _ := stats.LoadSettings(st); !s.Enabled || !s.IncludeAnonymous {
		t.Fatalf("settings after on: %+v", s)
	}
	now := time.Now()
	rec := stats.Recorder{StateDir: st, Store: stats.OpenJSONL(st)}
	rec.Record(stats.Row{Start: now, End: now, Direction: "send", Recipients: 2, Bytes: 2048, Chunks: 1, Path: "lan", Mode: "e2e", Result: "completed"})
	rec.Record(stats.Row{Start: now, End: now, Direction: "receive", Recipients: 1, Bytes: 100, Chunks: 1, Path: "relay", Mode: "e2e", Anonymous: true, Result: "failed"})

	out, _, rc := runCLI(t, st, "stats", "--json")
	var v struct {
		Totals stats.Totals `json:"totals"`
		Rows   []stats.Row  `json:"rows"`
	}
	if rc != 0 || json.Unmarshal([]byte(out), &v) != nil || len(v.Rows) != 2 ||
		v.Totals != (stats.Totals{Sessions: 2, Completed: 1, Failed: 1, Sent: 2048, Received: 100}) {
		t.Fatalf("stats: %d %s", rc, out)
	}
	if out, _, rc := runCLI(t, st, "stats"); rc != 0 || !strings.Contains(out, "2 transfers (1 completed, 1 failed)") || !strings.Contains(out, "anonymous") {
		t.Fatalf("stats (text): %d %s", rc, out)
	}
	csv, _, rc := runCLI(t, st, "stats", "export", "--format", "csv")
	if lines := strings.Split(strings.TrimSpace(csv), "\n"); rc != 0 || len(lines) != 3 || !strings.HasPrefix(lines[0], "start,end,direction") || !strings.Contains(lines[2], ",relay,e2e,true,failed") {
		t.Fatalf("csv: %d %s", rc, csv)
	}
	if out, _, rc := runCLI(t, st, "stats", "export"); rc != 0 || !strings.Contains(out, `"duration_ms"`) {
		t.Fatalf("json export: %d %s", rc, out)
	}

	if _, errOut, rc := runCLI(t, st, "stats", "clear"); rc != 2 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("clear without --yes: %d %s", rc, errOut)
	}
	if _, errOut, rc := runCLI(t, st, "stats", "clear", "--yes"); rc != 0 {
		t.Fatalf("clear: %d %s", rc, errOut)
	}
	if rows, _ := stats.OpenJSONL(st).Rows(); len(rows) != 0 {
		t.Fatalf("rows after clear: %+v", rows)
	}
	if _, _, rc := runCLI(t, st, "stats", "off"); rc != 0 {
		t.Fatal("stats off failed")
	}
	if s, _ := stats.LoadSettings(st); s.Enabled {
		t.Fatal("still on after off")
	}
}
