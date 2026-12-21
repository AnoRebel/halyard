package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/stats"
)

// The stats routes read, turn on and clear the device's statistics.
func TestStatsRoutes(t *testing.T) {
	e, _ := start(t)
	ctx := context.Background()
	c, err := Connect(ctx, e.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	if s, err := c.Stats(ctx); err != nil || s.Settings.Enabled || len(s.Rows) != 0 {
		t.Fatalf("before: %+v %v", s, err)
	}
	if s, err := c.SetStatsSettings(ctx, stats.Settings{Enabled: true}); err != nil || !s.Enabled {
		t.Fatalf("on: %+v %v", s, err)
	}
	now := time.Now()
	stats.Recorder{StateDir: e.StateDir(), Store: stats.OpenJSONL(e.StateDir())}.Record(stats.Row{Start: now, End: now, Direction: "send", Bytes: 5, Result: "completed"})
	if s, _ := c.Stats(ctx); len(s.Rows) != 1 || s.Totals.Sent != 5 || !s.Settings.Enabled {
		t.Fatalf("after a run: %+v", s)
	}
	if err := c.ClearStats(ctx); err != nil {
		t.Fatal(err)
	}
	if s, _ := c.Stats(ctx); len(s.Rows) != 0 {
		t.Fatalf("after clear: %+v", s)
	}
}
