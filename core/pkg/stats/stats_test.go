package stats_test

import (
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/stats/sqlitestats"
)

// Both stores keep, return and clear the same rows; the recorder writes
// only when stats are on.
func TestStores(t *testing.T) {
	dir := t.TempDir()
	sq, err := sqlitestats.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer sq.Close()
	now := time.Unix(1_800_000_000, 0)
	row := stats.Row{Start: now, End: now.Add(time.Second), Direction: "send", Recipients: 2, Bytes: 10, Chunks: 1,
		DurationMS: 1000, Path: "lan", Mode: "e2e", Result: "completed"}
	for name, s := range map[string]stats.Store{"jsonl": stats.OpenJSONL(dir), "sqlite": sq} {
		rc := stats.Recorder{StateDir: dir, Store: s}
		stats.SaveSettings(dir, stats.Settings{})
		if err := rc.Record(row); err != nil {
			t.Fatal(err)
		}
		if rows, _ := s.Rows(); len(rows) != 0 {
			t.Fatalf("%s: recorded while off", name)
		}
		stats.SaveSettings(dir, stats.Settings{Enabled: true})
		rc.Record(row)
		anon := row
		anon.Anonymous = true
		rc.Record(anon) // not included
		rows, err := s.Rows()
		if err != nil || len(rows) != 1 || !rows[0].Start.Equal(row.Start) || rows[0].Path != "lan" || rows[0].Recipients != 2 {
			t.Fatalf("%s: %+v %v", name, rows, err)
		}
		if tot := stats.Sum(rows); tot.Sessions != 1 || tot.Completed != 1 || tot.Sent != 10 {
			t.Fatalf("%s totals: %+v", name, tot)
		}
		if err := s.Clear(); err != nil {
			t.Fatal(err)
		}
		if rows, _ := s.Rows(); len(rows) != 0 {
			t.Fatalf("%s: rows after clear", name)
		}
	}
}
