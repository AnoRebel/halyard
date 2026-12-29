package hub

import (
	"bytes"
	"context"
	"log/slog"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// With stats on, relayed sessions become aggregate counters that hold no
// device, address or content; an anonymous session adds to the day's total
// only, until the admin includes anonymous sessions. Metrics use the
// labels path, mode and result only.
func TestServerStats(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	cfg.Stats.Enabled = true
	env := start(t, cfg)
	b := newEngine(t)
	if err := b.UseRendezvous(ctx, env.url, ""); err != nil {
		t.Fatal(err)
	}
	relay := func(from *engine.Engine) {
		t.Helper()
		pairEngines(t, ctx, from, b)
		ln, err := b.Listen(ctx, rendezvous.TransportRelay+":")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go b.ReceiveOnce(ctx, ln, engine.ReceiveOptions{Dest: t.TempDir()})
		info, err := from.Send(ctx, engine.SendRequest{Text: "SECRET-CONTENT", To: []engine.Target{{Peer: "b", Addr: rendezvous.TransportRelay + ":" + b.Identity().ID()}}})
		if err != nil {
			t.Fatal(err)
		}
		if f, _ := from.Wait(ctx, info.ID); f.State != engine.StateCompleted {
			t.Fatalf("%+v", f)
		}
	}
	counters := func(want int64) map[string]store.StatRow {
		t.Helper()
		for ctx.Err() == nil {
			rows, _ := env.st.Stats(ctx)
			out := map[string]store.StatRow{}
			for _, r := range rows {
				out[r.Path+"/"+r.Mode+"/"+r.Result] = r
			}
			if out["all//"].Sessions == want {
				return out
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("the day's total never reached %d sessions", want)
		return nil
	}
	mk := func(anon bool) *engine.Engine {
		var c engine.Config
		if anon {
			c = engine.Config{Anonymous: true}
		} else {
			c = engine.Config{StateDir: t.TempDir(), FileKeyStore: true}
		}
		e, err := engine.New(c)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close() })
		if err := e.UseRendezvous(ctx, env.url, ""); err != nil {
			t.Fatal(err)
		}
		return e
	}

	a := mk(false)
	relay(a)
	got := counters(1)
	if r := got["relay/e2e/ended"]; r.Sessions != 1 || r.Bytes == 0 {
		t.Fatalf("relay counter: %+v", got)
	}
	relay(mk(true))
	got = counters(2)
	if got["relay/e2e/ended"].Sessions != 1 {
		t.Fatalf("an anonymous session reached the detailed counters: %+v", got)
	}
	var m bytes.Buffer
	env.hub.WriteMetrics(&m)
	if !strings.Contains(m.String(), `halyard_sessions_total{path="relay",mode="e2e",result="ended"} 1`) ||
		!strings.Contains(m.String(), "halyard_sessions_all_total 2") {
		t.Fatalf("metrics:\n%s", m.String())
	}

	env.hub.SetStatsSettings(StatsSettings{Enabled: true, IncludeAnonymous: true})
	relay(mk(true))
	got = counters(3)
	if got["relay/e2e/ended"].Sessions != 2 {
		t.Fatalf("an included anonymous session is missing: %+v", got)
	}

	rows, _ := env.st.Stats(ctx)
	for _, r := range rows {
		s := r.Day + r.Path + r.Mode + r.Result
		for _, secret := range []string{a.Identity().ID(), b.Identity().ID(), "127.0.0.1", "SECRET"} {
			if strings.Contains(s, secret) {
				t.Fatalf("counter %+v holds %q", r, secret)
			}
		}
	}
	var cols []string
	q, err := env.st.DB().QueryContext(ctx, `SELECT name FROM pragma_table_info('stats') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	for q.Next() {
		var c string
		q.Scan(&c)
		cols = append(cols, c)
	}
	q.Close()
	if strings.Join(cols, ",") != "day,path,mode,result,sessions,bytes" {
		t.Fatalf("stats table columns: %v", cols)
	}
	m.Reset()
	env.hub.WriteMetrics(&m)
	for _, l := range regexp.MustCompile(`([a-z_]+)="`).FindAllStringSubmatch(m.String(), -1) {
		if l[1] != "path" && l[1] != "mode" && l[1] != "result" && l[1] != "le" {
			t.Fatalf("metrics label %q:\n%s", l[1], m.String())
		}
	}
}

// With stats off nothing is stored.
func TestServerStatsOff(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	env := start(t, cfg)
	a, b := newEngine(t), newEngine(t)
	pairEngines(t, ctx, a, b)
	for _, en := range []*engine.Engine{a, b} {
		if err := en.UseRendezvous(ctx, env.url, ""); err != nil {
			t.Fatal(err)
		}
	}
	ln, _ := b.Listen(ctx, rendezvous.TransportRelay+":")
	go b.ReceiveOnce(ctx, ln, engine.ReceiveOptions{Dest: t.TempDir()})
	info, _ := a.Send(ctx, engine.SendRequest{Text: "x", To: []engine.Target{{Peer: "b", Addr: rendezvous.TransportRelay + ":" + b.Identity().ID()}}})
	if f, _ := a.Wait(ctx, info.ID); f.State != engine.StateCompleted {
		t.Fatalf("%+v", f)
	}
	time.Sleep(200 * time.Millisecond)
	if rows, _ := env.st.Stats(ctx); len(rows) != 0 {
		t.Fatalf("stored while off: %+v", rows)
	}
}

// Drops count in a device's statistics: an upload as a sent run, a
// download as a received one, both with path "drop".
func TestDropsInDeviceStats(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	env := start(t, cfg)
	mk := func() (*engine.Engine, string) {
		dir := t.TempDir()
		if err := stats.SaveSettings(dir, stats.Settings{Enabled: true}); err != nil {
			t.Fatal(err)
		}
		e, err := engine.New(engine.Config{StateDir: dir, FileKeyStore: true, Stats: &stats.Recorder{StateDir: dir, Store: stats.OpenJSONL(dir)}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close() })
		if err := e.UseRendezvous(ctx, env.url, ""); err != nil {
			t.Fatal(err)
		}
		return e, dir
	}
	a, adir := mk()
	b, bdir := mk()
	const text = "a drop to count"
	d, err := a.SendDrop(ctx, engine.DropRequest{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ReceiveDrop(ctx, engine.DropFetch{Ref: d.Link, Dest: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ dir, direction string }{{adir, "send"}, {bdir, "receive"}} {
		rows, _ := stats.OpenJSONL(c.dir).Rows()
		if len(rows) != 1 || rows[0].Direction != c.direction || rows[0].Path != "drop" || rows[0].Result != "completed" || rows[0].Bytes != int64(len(text)) {
			t.Fatalf("%s rows: %+v", c.direction, rows)
		}
	}
	// A link that doesn't work is a failed receive.
	gone := strings.Replace(d.Link, "/d/"+d.ID, "/d/"+strings.Repeat("0", len(d.ID)), 1)
	if gone == d.Link {
		t.Fatalf("link %q doesn't hold the ID %q", d.Link, d.ID)
	}
	if _, err := b.ReceiveDrop(ctx, engine.DropFetch{Ref: gone, Dest: t.TempDir()}); err == nil {
		t.Fatal("a missing drop was received")
	}
	if rows, _ := stats.OpenJSONL(bdir).Rows(); len(rows) != 2 || rows[1].Result != "failed" {
		t.Fatalf("after a failed receive: %+v", rows)
	}
}

// With /metrics served, its counters carry on across a restart, and are
// kept even with [stats] enabled off.
func TestMetricsSurviveRestart(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Defaults(config.SelfHost)
	cfg.Stats.MetricsListen = "127.0.0.1:0"
	log := slog.New(slog.DiscardHandler)
	h := New(cfg, st, log)
	h.countSession("relay", "e2e", "ended", 1000, time.Second, false)
	h.countSession("relay", "e2e", "ended", 500, time.Second, true) // anonymous: total only
	for i := 0; i < 100; i++ {
		if rows, _ := st.StatTotals(context.Background()); len(rows) == 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.Close()

	var m bytes.Buffer
	New(cfg, st, log).WriteMetrics(&m)
	for _, want := range []string{
		"halyard_sessions_all_total 2", "halyard_session_bytes_all_total 1500",
		`halyard_sessions_total{path="relay",mode="e2e",result="ended"} 1`,
		`halyard_session_bytes_total{path="relay",mode="e2e",result="ended"} 1000`,
	} {
		if !strings.Contains(m.String(), want) {
			t.Fatalf("after a restart, missing %q:\n%s", want, m.String())
		}
	}

	// Without metrics and stats, nothing is kept.
	st2, _ := store.Open(t.TempDir())
	defer st2.Close()
	h2 := New(config.Defaults(config.SelfHost), st2, log)
	h2.countSession("relay", "e2e", "ended", 1, time.Second, false)
	time.Sleep(100 * time.Millisecond)
	if rows, _ := st2.Stats(context.Background()); len(rows) != 0 {
		t.Fatalf("kept with metrics and stats off: %+v", rows)
	}
}

// Many sessions ending at once don't each start a database write.
func TestStatsWritesBounded(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Defaults(config.SelfHost)
	cfg.Stats.Enabled = true
	h := New(cfg, st, slog.New(slog.DiscardHandler))
	before := runtime.NumGoroutine()
	const n = 500
	for range n {
		h.countSession("relay", "e2e", "ended", 1, time.Second, false)
	}
	if extra := runtime.NumGoroutine() - before; extra > 50 { // a few come from the database and the runtime
		t.Fatalf("%d goroutines for %d sessions", extra, n)
	}
	for i := 0; i < 500; i++ {
		if rows, _ := st.StatTotals(context.Background()); len(rows) == 2 && rows[0].Sessions == n && rows[1].Sessions == n {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	rows, _ := st.StatTotals(context.Background())
	t.Fatalf("not all sessions were written: %+v", rows)
}

// TestCloseWritesQueuedStats: counters queued when the server stops still
// reach the database.
func TestCloseWritesQueuedStats(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Defaults(config.SelfHost)
	cfg.Stats.Enabled = true
	h := New(cfg, st, slog.New(slog.DiscardHandler))
	const n = 200
	for range n {
		h.countSession("relay", "e2e", "ended", 1, time.Second, false)
	}
	h.Close()
	if rows, _ := st.StatTotals(context.Background()); len(rows) != 2 || rows[0].Sessions != n {
		t.Fatalf("after Close: %+v, want %d sessions", rows, n)
	}
	h.countSession("relay", "e2e", "ended", 1, time.Second, false) // a relay ending after Close
	h.statWG.Wait()
	if rows, _ := st.StatTotals(context.Background()); rows[0].Sessions != n {
		t.Fatalf("counted after Close: %+v", rows)
	}
}

// A full queue drops whole sessions, never half of one.
func TestStatQueueKeepsSessionsWhole(t *testing.T) {
	h := New(config.Defaults(config.SelfHost), nil, slog.New(slog.DiscardHandler))
	h.statsMu.Lock()
	h.statBusy = true // no writer: the queue only fills
	h.statsMu.Unlock()
	for range maxStatQueue + 3 {
		h.queueStats(statWrite{path: "relay"}, statWrite{path: "all"})
	}
	h.statsMu.Lock()
	defer h.statsMu.Unlock()
	if len(h.statQ) != maxStatQueue {
		t.Fatalf("%d sessions queued", len(h.statQ))
	}
	for _, ws := range h.statQ {
		if len(ws) != 2 {
			t.Fatalf("a session lost a counter: %+v", ws)
		}
	}
}

// A full queue keeps the newest sessions, dropping the oldest.
func TestStatQueueKeepsNewest(t *testing.T) {
	h := New(config.Defaults(config.SelfHost), nil, slog.New(slog.DiscardHandler))
	h.statsMu.Lock()
	h.statBusy = true
	h.statsMu.Unlock()
	for i := range maxStatQueue + 3 {
		h.queueStats(statWrite{path: "relay", n: int64(i)})
	}
	h.statsMu.Lock()
	defer h.statsMu.Unlock()
	if first, last := h.statQ[0][0].n, h.statQ[len(h.statQ)-1][0].n; first != 3 || last != maxStatQueue+2 {
		t.Fatalf("kept %d..%d, want 3..%d", first, last, maxStatQueue+2)
	}
}

// A database that never answers can't hold up shutting down; the drop after
// Close is logged once, not once per session.
func TestCloseBoundedOnStuckDatabase(t *testing.T) {
	old := statFlushTimeout
	statFlushTimeout = 200 * time.Millisecond
	defer func() { statFlushTimeout = old }()
	var logs bytes.Buffer
	cfg := config.Defaults(config.SelfHost)
	cfg.Stats.Enabled = true
	h := New(cfg, nil, slog.New(slog.NewTextHandler(&logs, nil)))
	h.addStat = func(ctx context.Context, _, _, _, _ string, _ int64) error { <-ctx.Done(); return ctx.Err() }
	for range 50 {
		h.countSession("relay", "e2e", "ended", 1, time.Second, false)
	}
	start := time.Now()
	h.Close()
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("Close took %v", took)
	}
	if !strings.Contains(logs.String(), "didn't finish in time") {
		t.Fatalf("no drop logged: %s", logs.String())
	}
	for range 5 {
		h.countSession("relay", "e2e", "ended", 1, time.Second, false)
	}
	if n := strings.Count(logs.String(), "server is shutting down"); n != 1 {
		t.Fatalf("shutdown drop logged %d times", n)
	}
}
