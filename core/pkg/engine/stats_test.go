package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/stats"
)

// TestStatsOptIn: with stats off nothing is written; on, a finished send
// and receive are recorded with the expected fields; anonymous runs only
// when included; clearing removes every row.
func TestStatsOptIn(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	src := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(src, []byte("counted, not named"), 0o644)
	send := func(from *Engine, peer string) {
		t.Helper()
		ln, _ := b.Listen(ctx, "")
		done := make(chan struct{})
		go func() { b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: t.TempDir()}); close(done) }()
		info, err := from.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: peer, Addr: ln.Addr().String()}}})
		if err != nil {
			t.Fatal(err)
		}
		if f, _ := from.Wait(ctx, info.ID); f.State != StateCompleted {
			t.Fatalf("send: %+v", f)
		}
		<-done
	}

	send(a, "b")
	for _, e := range []*Engine{a, b} {
		if _, err := os.Stat(filepath.Join(e.StateDir(), "stats.jsonl")); !os.IsNotExist(err) {
			t.Fatal("stats were written while off")
		}
	}

	for _, e := range []*Engine{a, b} {
		if err := e.SetStatsSettings(stats.Settings{Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	send(a, "b")
	rows, err := a.Stats()
	if err != nil || len(rows) != 1 {
		t.Fatalf("sender rows: %+v %v", rows, err)
	}
	r := rows[0]
	if r.Direction != "send" || r.Recipients != 1 || r.Bytes != int64(len("counted, not named")) || r.Chunks != 1 ||
		r.Mode != "e2e" || r.Result != "completed" || r.Path == "" || r.Anonymous || r.End.Before(r.Start) {
		t.Fatalf("sender row: %+v", r)
	}
	if rows, _ := b.Stats(); len(rows) != 1 || rows[0].Direction != "receive" || rows[0].Result != "completed" {
		t.Fatalf("receiver rows: %+v", rows)
	}
	raw, _ := os.ReadFile(filepath.Join(a.StateDir(), "stats.jsonl"))
	for _, secret := range []string{"note.txt", "counted, not named", b.Identity().ID(), "\"b\""} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("stats hold %q: %s", secret, raw)
		}
	}

	// Anonymous runs of this device are kept only when included (the
	// opt-in history).
	anon, err := a.NewAnonymous(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer anon.Close()
	pair(t, anon, b) // engine-level: an anonymous engine can pair for the test
	send(anon, "b")
	if rows, _ := a.Stats(); len(rows) != 1 {
		t.Fatalf("an anonymous run was kept without the opt-in: %+v", rows)
	}
	a.SetStatsSettings(stats.Settings{Enabled: true, IncludeAnonymous: true})
	send(anon, "b")
	if rows, _ := a.Stats(); len(rows) != 2 || !rows[1].Anonymous {
		t.Fatalf("an included anonymous run: %+v", rows)
	}

	if err := a.ClearStats(); err != nil {
		t.Fatal(err)
	}
	if rows, _ := a.Stats(); len(rows) != 0 {
		t.Fatalf("after clear: %+v", rows)
	}
}
