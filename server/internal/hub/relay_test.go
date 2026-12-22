package hub

import (
	"context"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/transport"
	"github.com/AnoRebel/halyard/server/internal/config"
)

func newEngine(t *testing.T) *engine.Engine {
	t.Helper()
	e, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func pairEngines(t *testing.T, ctx context.Context, a, b *engine.Engine) {
	t.Helper()
	ln, err := transport.Loopback{}.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	o, _ := b.PairOffer(time.Minute)
	errc := make(chan error, 1)
	go func() { _, err := b.PairAccept(ctx, ln, o, "a"); errc <- err }()
	if _, err := a.PairJoin(ctx, ln.Addr().String(), o.Code, "b"); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

// Two devices transfer through the relay of this server; the server's logs
// and database never contain the content.
func TestRelayTransferOpaque(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	e := start(t, cfg)
	a, b := newEngine(t), newEngine(t)
	pairEngines(t, ctx, a, b)
	for _, en := range []*engine.Engine{a, b} {
		if err := en.UseRendezvous(ctx, e.url, ""); err != nil {
			t.Fatal(err)
		}
	}
	ln, err := b.Listen(ctx, rendezvous.TransportRelay+":")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan engine.SessionInfo, 1)
	go func() { i, _ := b.ReceiveOnce(ctx, ln, engine.ReceiveOptions{Dest: t.TempDir()}); got <- i }()
	const marker = "PLAINTEXT-MARKER-relay-opacity"
	info, err := a.Send(ctx, engine.SendRequest{Text: marker, To: []engine.Target{{Peer: "b", Addr: rendezvous.TransportRelay + ":" + b.Identity().ID()}}})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != engine.StateCompleted || f.Peers[0].Path != rendezvous.TransportRelay {
		t.Fatalf("%+v", f)
	}
	if ri := <-got; ri.Text == nil || ri.Text.Data != marker {
		t.Fatalf("%+v", ri)
	}
	if strings.Contains(e.logs.String(), "MARKER") || !strings.Contains(e.logs.String(), "relay opened") {
		t.Fatalf("logs:\n%s", e.logs.String())
	}
	e.st.Close() // flush the WAL into the files read below
	matches, _ := filepath.Glob(filepath.Join(e.dir, "*"))
	if len(matches) == 0 {
		t.Fatal("no database files")
	}
	for _, m := range matches {
		if b, _ := os.ReadFile(m); strings.Contains(string(b), "MARKER") {
			t.Fatalf("%s contains the content", m)
		}
	}
}

// The server refuses a relay for a session declared transport or none,
// whatever the client does.
func TestRelayRefusesNonE2E(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	peer := dial(t, ctx, e.url, newID(), "")
	ws, _, err := websocket.Dial(ctx, e.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	read := func() proto.Message {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, m, err := proto.Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	write := func(m proto.Message) {
		b, _ := proto.Encode(m, "1")
		ws.Write(ctx, websocket.MessageText, b)
	}
	ch := read().(*proto.Challenge)
	id := newID()
	write(proto.Auth{Key: id.Public(), Sig: ed25519.Sign(ed25519.NewKeyFromSeed(id.Seed()), append([]byte(proto.AuthLabel), ch.Nonce...))})
	read() // welcome
	for _, mode := range []string{"transport", "none", ""} {
		write(proto.RelayOpen{Session: "s", Peer: peer.DeviceID(), Mode: mode})
		if m, ok := read().(*proto.Error); !ok || m.Code != proto.CodeForbidden {
			t.Fatalf("mode %q: %+v", mode, m)
		}
	}
	write(proto.RelayOpen{Session: "s", Peer: id.ID(), Mode: "e2e"})
	if m, ok := read().(*proto.Error); !ok || m.Code != proto.CodeBadRequest {
		t.Fatalf("relay to itself: %+v", m)
	}
}

// A relay nobody joins is dropped after the join timeout.
func TestUnjoinedRelayExpires(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a, b := dial(t, ctx, e.url, newID(), ""), dial(t, ctx, e.url, newID(), "")
	if _, err := a.OpenRelay(ctx, "s", b.DeviceID(), "e2e"); err != nil {
		t.Fatal(err)
	}
	count := func() int { e.hub.mu.Lock(); defer e.hub.mu.Unlock(); return len(e.hub.relays) }
	if count() != 2 {
		t.Fatal("relay not allocated")
	}
	e.hub.Expire()
	if count() != 2 {
		t.Fatal("dropped too early")
	}
	e.hub.mu.Lock()
	e.hub.now = func() time.Time { return time.Now().Add(relayJoinTimeout + time.Second) }
	e.hub.mu.Unlock()
	e.hub.Expire()
	if count() != 0 {
		t.Fatal("unjoined relay kept")
	}
}
