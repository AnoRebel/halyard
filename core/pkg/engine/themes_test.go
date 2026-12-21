package engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/themes"
)

func TestThemeSync(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	ln, err := b.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	bp, _ := a.peers.Find("b")
	bp.Addrs = []string{ln.Addr().String()}
	a.peers.Put(bp)

	a.Themes().SetSettings(themes.Settings{Sync: true})
	a.Themes().Put("custom-tide", json.RawMessage(`{"label":"Tide"}`), false)
	// b hasn't turned theme sync on: nothing moves, and that's no error.
	if changed, err := a.SyncThemes(ctx); err != nil || changed {
		t.Fatalf("b off: %v %v", changed, err)
	}
	if _, d, _ := b.Themes().Get(); len(d.Themes) != 0 {
		t.Fatal("theme reached a device with theme sync off")
	}

	b.Themes().SetSettings(themes.Settings{Sync: true})
	b.Themes().Put("custom-kelp", json.RawMessage(`{"label":"Kelp"}`), false)
	got, stop := b.Events(16)
	defer stop()
	if changed, err := a.SyncThemes(ctx); err != nil || !changed {
		t.Fatalf("sync: %v %v", changed, err)
	}
	_, da, _ := a.Themes().Get()
	_, db, _ := b.Themes().Get()
	if len(da.Themes) != 2 || len(db.Themes) != 2 {
		t.Fatalf("not both ways: a %v b %v", da.Themes, db.Themes)
	}
	select {
	case ev := <-got:
		if ev.Kind != "themes" {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("b's app not told")
	}

	// A deletion on a removes it on b.
	a.Themes().Put("custom-kelp", nil, true)
	a.SyncThemes(ctx)
	if _, db, _ = b.Themes().Get(); !db.Themes["custom-kelp"].Deleted {
		t.Fatal("deletion not carried")
	}
	// The theme choice travels only where both opt in.
	a.Themes().SetSettings(themes.Settings{Sync: true, SyncActive: true})
	a.Themes().SetActive("custom-tide")
	a.SyncThemes(ctx)
	if _, db, _ = b.Themes().Get(); db.Active != nil {
		t.Fatal("choice reached a device that didn't opt in")
	}
	b.Themes().SetSettings(themes.Settings{Sync: true, SyncActive: true})
	a.SyncThemes(ctx)
	if _, db, _ = b.Themes().Get(); db.Active == nil || db.Active.ID != "custom-tide" {
		t.Fatalf("choice not carried: %+v", db.Active)
	}
}
