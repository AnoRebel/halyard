package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/stats"
)

// writeStats writes the rows the save dialog's file gets, as csv or json.
func TestWriteStats(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	rows := []stats.Row{{Start: now, End: now, Direction: "send", Recipients: 1, Bytes: 5, Path: "drop", Mode: "e2e", Result: "completed"}}
	dir := t.TempDir()
	csvPath, jsonPath := filepath.Join(dir, "s.csv"), filepath.Join(dir, "s.json")
	if err := writeStats(csvPath, "csv", rows); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(csvPath)
	if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != 2 || !strings.HasPrefix(lines[0], "start,end,direction") || !strings.Contains(lines[1], "2026-12-21T10:00:00Z") {
		t.Fatalf("csv:\n%s", b)
	}
	if err := writeStats(jsonPath, "json", rows); err != nil {
		t.Fatal(err)
	}
	var back []stats.Row
	b, _ = os.ReadFile(jsonPath)
	if json.Unmarshal(b, &back) != nil || len(back) != 1 || back[0].Bytes != 5 {
		t.Fatalf("json:\n%s", b)
	}
}
