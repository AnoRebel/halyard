package hub

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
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
