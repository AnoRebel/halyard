package hub

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/server/internal/config"
)

// A running daemon with no server connects to one through its API, then
// uses a code another device shows: what that device sends waits for an
// answer and arrives once accepted.
func TestDaemonServerAndCode(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	e := start(t, cfg)
	a, b := newEngine(t), newEngine(t)
	if err := a.UseRendezvous(ctx, e.url, ""); err != nil {
		t.Fatal(err)
	}
	ln, info, err := daemon.Listen(daemon.DefaultEndpoint(b.StateDir()), false)
	if err != nil {
		t.Fatal(err)
	}
	go daemon.Serve(ctx, b, ln, info)
	go daemon.Receive(ctx, b)
	var c *daemon.Client
	for c == nil {
		c, _ = daemon.Connect(ctx, b.StateDir())
		time.Sleep(20 * time.Millisecond)
	}
	dest := t.TempDir()
	if _, err := c.SetReceiveSettings(ctx, engine.ReceiveSettings{Dest: dest}); err != nil {
		t.Fatal(err)
	}

	if s, err := c.Server(ctx); err != nil || s.URL != "" {
		t.Fatalf("server before: %+v %v", s, err)
	}
	if _, err := c.JoinCode(ctx, "x-1234-5678", false); err == nil {
		t.Fatal("joined a code with no server")
	}
	for range 2 { // the same server again is fine
		if s, err := c.UseServer(ctx, e.url, ""); err != nil || s.URL != e.url {
			t.Fatalf("use server: %+v %v", s, err)
		}
	}
	if _, err := c.UseServer(ctx, e.url+"x", ""); err == nil {
		t.Fatal("switched servers at runtime")
	}

	lns, err := a.ServerListeners(ctx)
	if err != nil {
		t.Fatal(err)
	}
	code, err := a.NewCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	trusted := make(chan error, 1)
	go func() { _, err := a.AwaitCode(ctx, lns, code); trusted <- err }()
	p, err := c.JoinCode(ctx, code.Code, false)
	if err != nil || p.ID != a.Identity().ID() {
		t.Fatalf("join: %+v %v", p, err)
	}
	if err := <-trusted; err != nil {
		t.Fatal(err)
	}

	src := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(src, []byte("through the code"), 0o600)
	// The daemon listens through the server it connected to at runtime.
	s, err := a.Send(ctx, engine.SendRequest{Paths: []string{src}, To: []engine.Target{{Peer: b.Identity().ID(), Addr: rendezvous.TransportRelay + ":" + b.Identity().ID()}}})
	if err != nil {
		t.Fatal(err)
	}
	var reqs []engine.Request
	for len(reqs) == 0 && ctx.Err() == nil {
		reqs, _ = c.Requests(ctx)
		time.Sleep(50 * time.Millisecond)
	}
	if len(reqs) != 1 || reqs[0].Paired {
		t.Fatalf("requests: %+v", reqs)
	}
	if err := c.Answer(ctx, reqs[0].Session, true); err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, s.ID); f.State != engine.StateCompleted {
		t.Fatalf("send: %+v", f)
	}
	var got []byte
	for got == nil && ctx.Err() == nil {
		got, _ = os.ReadFile(filepath.Join(dest, "note.txt"))
		time.Sleep(50 * time.Millisecond)
	}
	if string(got) != "through the code" {
		t.Fatalf("received %q", got)
	}

	// A declined transfer tells the sender, through the server too.
	s, err = a.Send(ctx, engine.SendRequest{Text: "no thanks", To: []engine.Target{{Peer: b.Identity().ID(), Addr: rendezvous.TransportRelay + ":" + b.Identity().ID()}}})
	if err != nil {
		t.Fatal(err)
	}
	for reqs = nil; len(reqs) == 0 && ctx.Err() == nil; time.Sleep(50 * time.Millisecond) {
		reqs, _ = c.Requests(ctx)
	}
	if err := c.Answer(ctx, reqs[0].Session, false); err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, s.ID); f.State != engine.StateDeclined {
		t.Fatalf("after decline: %+v", f)
	}
}
