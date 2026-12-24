package engine

import (
	"context"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

type sourceFunc func(context.Context) ([]discovery.Peer, error)

func (f sourceFunc) Peers(ctx context.Context) ([]discovery.Peer, error) { return f(ctx) }

// TestOverlayPeersProbe: only overlay peers that answer the probe are listed,
// with their proven device ID and only the endpoints that answered. No
// pairing is needed to probe.
func TestOverlayPeersProbe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b := newEngine(t)
	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rctx, stop := context.WithCancel(ctx)
	go b.Receive(rctx, ln, ReceiveOptions{Dest: t.TempDir()})
	dead, _ := b.Listen(ctx, "lan:127.0.0.1:0")
	deadAddr := dead.Addr().String()
	dead.Close()

	live := transport.Endpoint{Transport: "tailscale", Addr: ln.Addr().String()}
	gone := transport.Endpoint{Transport: "tailscale", Addr: deadAddr}
	calls := 0
	src := sourceFunc(func(context.Context) ([]discovery.Peer, error) {
		calls++
		return []discovery.Peer{
			{Name: "b", Source: discovery.SourceTailscale, Endpoints: []transport.Endpoint{gone, live}},
			{Name: "ghost", Source: discovery.SourceTailscale, Endpoints: []transport.Endpoint{gone}},
		}, nil
	})
	unavailable := sourceFunc(func(context.Context) ([]discovery.Peer, error) { return nil, discovery.ErrUnavailable })
	a, err := New(Config{StateDir: t.TempDir(), FileKeyStore: true, Overlays: []OverlaySource{unavailable, src}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	start := time.Now()
	ps, err := a.OverlayPeers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Name != "b" || ps[0].ID != b.Identity().ID() ||
		len(ps[0].Endpoints) != 1 || ps[0].Endpoints[0] != live {
		t.Fatalf("peers: %+v", ps)
	}
	if d := time.Since(start); d > probeTimeout+time.Second {
		t.Fatalf("endpoints were not probed in parallel: %v", d)
	}

	// Within the TTL the result is reused: b stops answering, still listed.
	stop()
	ln.Close()
	if ps, _ := a.OverlayPeers(ctx); len(ps) != 1 || calls != 2 {
		t.Fatalf("cached: %+v (source calls %d)", ps, calls)
	}
}

// TestPeersBySource: a paired peer found on Tailscale is listed with that
// source, and sending with Source or to the @tailscale group uses the
// overlay path.
func TestPeersBySource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b := newEngine(t)
	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	ts := sourceFunc(func(context.Context) ([]discovery.Peer, error) {
		return []discovery.Peer{{Name: "b-host", Source: discovery.SourceTailscale,
			Endpoints: []transport.Endpoint{{Transport: "tailscale", Addr: ln.Addr().String()}}}}, nil
	})
	a, err := New(Config{StateDir: t.TempDir(), FileKeyStore: true, Chunking: small, Overlays: []OverlaySource{ts}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	pair(t, a, b)

	vs, err := a.Peers(ctx, PeersOptions{Sources: []string{"tailscale"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].ID != b.Identity().ID() || !vs[0].Paired || vs[0].Name != "b" ||
		len(vs[0].Sources) != 1 || vs[0].Sources[0] != "tailscale" {
		t.Fatalf("views: %+v", vs)
	}
	if _, err := a.Peers(ctx, PeersOptions{Sources: []string{"bluetooth"}}); err == nil {
		t.Fatal("unknown source accepted")
	}

	for _, to := range []Target{{Peer: "b", Source: "tailscale"}, {Peer: "@tailscale"}, {Peer: "b"}} { // the last: no saved address, so it is looked up
		info, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{to}})
		if err != nil {
			t.Fatal(to, err)
		}
		if f, _ := a.Wait(ctx, info.ID); f.State != StateCompleted || f.Path != "tailscale" {
			t.Fatalf("%+v: %+v", to, f)
		}
	}
	// b had another address when they paired: it is looked up again, unless
	// the user chose the address.
	p, err := a.peers.Find("b")
	if err != nil {
		t.Fatal(err)
	}
	p.Addrs = []string{"loopback:127.0.0.1:1"}
	if err := a.peers.Put(p); err != nil {
		t.Fatal(err)
	}
	for addr, want := range map[string]string{"": StateCompleted, "loopback:127.0.0.1:1": StateFailed} {
		info, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Addr: addr}}})
		if err != nil {
			t.Fatal(err)
		}
		if f, _ := a.Wait(ctx, info.ID); f.State != want {
			t.Fatalf("address %q: %+v", addr, f)
		}
	}
	if _, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Source: "netbird"}}}); err == nil {
		t.Fatal("b is not on netbird")
	}
}
