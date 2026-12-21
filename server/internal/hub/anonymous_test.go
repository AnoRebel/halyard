package hub

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// An anonymous device sends one file to two devices through the demo
// relay, each found by a one-shot code. Both receive it, and once it is
// gone the server holds nothing that names it: no log line, no usage row.
func TestAnonymousThroughDemoRelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := config.Defaults(config.Demo)
	cfg.STUNListen = ""
	env := start(t, cfg)

	a, err := engine.New(engine.Config{Anonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.UseRendezvous(ctx, env.url, ""); err != nil {
		t.Fatal(err)
	}
	anonID := a.Identity().ID()

	src := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(src, []byte("from nobody in particular"), 0o600)
	type got struct {
		dest string
		info engine.SessionInfo
		err  error
	}
	results := make(chan got, 2)
	var to []engine.Target
	for range 2 {
		r := newEngine(t)
		if err := r.UseRendezvous(ctx, env.url, ""); err != nil {
			t.Fatal(err)
		}
		lns, err := r.ServerListeners(ctx)
		if err != nil {
			t.Fatal(err)
		}
		c, err := r.NewCode(ctx)
		if err != nil {
			t.Fatal(err)
		}
		dest := t.TempDir()
		go func(lns []net.Listener) {
			i, err := r.ReceiveOnceOn(ctx, lns, engine.ReceiveOptions{Dest: dest, Code: c})
			results <- got{dest, i, err}
		}(lns)
		if _, err := a.JoinCode(ctx, c.Code); err != nil {
			t.Fatal(err)
		}
		id := r.Identity().ID()
		to = append(to, engine.Target{Peer: id, Addr: rendezvous.TransportRelay + ":" + id})
	}
	s, err := a.Send(ctx, engine.SendRequest{Paths: []string{src}, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, s.ID); f.State != engine.StateCompleted {
		t.Fatalf("send: %+v", f)
	}
	for range 2 {
		g := <-results
		if g.err != nil || g.info.State != engine.StateCompleted {
			t.Fatalf("receive: %+v %v", g.info, g.err)
		}
		if b, _ := os.ReadFile(filepath.Join(g.dest, "note.txt")); string(b) != "from nobody in particular" {
			t.Fatalf("received %q", b)
		}
	}
	a.Close()
	time.Sleep(200 * time.Millisecond) // the server notices the disconnect

	if strings.Contains(env.logs.String(), anonID) {
		t.Fatal("the server logged the anonymous device's ID")
	}
	day := store.Day(time.Now())
	if n, _ := env.st.Usage(ctx, day, "device:"+anonID); n != 0 {
		t.Fatalf("usage kept for the anonymous device: %d bytes", n)
	}
	if n, _ := env.st.Usage(ctx, day, "ip:127.0.0.1"); n == 0 {
		t.Fatal("the IP was not charged: the demo quota would not bound anonymous users")
	}
	env.hub.mu.Lock()
	defer env.hub.mu.Unlock()
	if env.hub.devices[anonID] != nil || len(env.hub.relays) != 0 {
		t.Fatal("the server still holds the anonymous device or its relays")
	}
	for _, tk := range env.hub.tickets {
		if tk.device == anonID {
			t.Fatal("the server still holds a code slot for the anonymous device")
		}
	}
}

// An anonymous device leaves a link drop: it is stored without a sender,
// and an anonymous device can open it.
func TestAnonymousLinkDrop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := config.Defaults(config.Demo)
	cfg.STUNListen = ""
	env := start(t, cfg)
	a, err := engine.New(engine.Config{Anonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.UseRendezvous(ctx, env.url, ""); err != nil {
		t.Fatal(err)
	}
	d, err := a.SendDrop(ctx, engine.DropRequest{Text: "left anonymously"})
	if err != nil || d.Link == "" {
		t.Fatal(d, err)
	}
	if x, ok, err := env.st.GetDrop(ctx, d.ID); err != nil || !ok || x.Sender != "" {
		t.Fatalf("drop row %+v %v %v: want no sender", x, ok, err)
	}
	b, err := engine.New(engine.Config{Anonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	res, err := b.ReceiveDrop(ctx, engine.DropFetch{Ref: d.Link, Dest: t.TempDir()})
	if err != nil || res.Text == nil || res.Text.Data != "left anonymously" {
		t.Fatal(res, err)
	}
	if strings.Contains(env.logs.String(), a.Identity().ID()) {
		t.Fatal("the server logged the anonymous sender")
	}
}
