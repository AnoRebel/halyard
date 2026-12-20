package engine

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// withRendezvous connects e to srv and registers punching then relay.
func withRendezvous(t *testing.T, ctx context.Context, e *Engine, srv *rvstub.Server) {
	t.Helper()
	c, err := rendezvous.Dial(ctx, srv.URL(), e.Identity(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := transport.NewUDPHost(pc)
	t.Cleanup(func() { h.Close() })
	p := rendezvous.NewPunch(c, h)
	e.Transports().Add(p, 2*time.Second)
	e.Transports().Add(rendezvous.RelayTransport{Client: c}, DialTimeout)
}

// TestPathSelection: with no address given, a direct path wins over punching
// and relay; punching wins over relay; relay is the fallback, and each
// session reports its path and the attempts that failed first.
func TestPathSelection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	stunAddr, stop, err := rvstub.STUN()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	srv := rvstub.New(rvstub.Options{STUN: stunAddr})
	defer srv.Close()

	a, b := newEngine(t), newEngine(t)
	pair(t, a, b) // pairing saves no address; case 1 adds one
	withRendezvous(t, ctx, a, srv)
	withRendezvous(t, ctx, b, srv)

	receive := func(ln net.Listener) <-chan SessionInfo {
		got := make(chan SessionInfo, 1)
		go func() { i, _ := b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: t.TempDir()}); got <- i }()
		return got
	}
	send := func() SessionInfo {
		t.Helper()
		info, err := a.Send(ctx, SendRequest{Text: "hello", To: []Target{{Peer: "b"}}})
		if err != nil {
			t.Fatal(err)
		}
		info, _ = a.Wait(ctx, info.ID)
		if info.State != StateCompleted {
			t.Fatalf("send: %+v", info)
		}
		return info
	}
	transports := func(as []transport.Attempt) []string {
		var out []string
		for _, a := range as {
			out = append(out, a.Endpoint.Transport)
		}
		return out
	}

	// 1. Direct: b listens where a saved it can be reached.
	direct, err := b.Listen(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := a.Paired().Find("b")
	p.Addrs = []string{direct.Addr().String()}
	a.Paired().Put(p)
	got := receive(direct)
	before := len(srv.Carried())
	info := send()
	if pi := info.Peers[0]; pi.Path != "loopback" || len(pi.Fallback) != 0 || info.Path != "loopback" {
		t.Fatalf("direct: path %q fallback %v", pi.Path, pi.Fallback)
	}
	if (<-got).Path != "loopback" || len(srv.Carried()) != before {
		t.Fatal("direct session touched the relay")
	}
	direct.Close()

	// 2. Punched: the direct address is gone; b answers punches.
	pln, err := b.Listen(ctx, rendezvous.TransportPunch+":")
	if err != nil {
		t.Fatal(err)
	}
	got = receive(pln)
	info = send()
	if pi := info.Peers[0]; pi.Path != rendezvous.TransportPunch || len(pi.Fallback) != 1 || pi.Fallback[0].Endpoint.Transport != "loopback" {
		t.Fatalf("punched: path %q fallback %v", pi.Path, transports(pi.Fallback))
	}
	if r := <-got; r.State != StateCompleted || r.Path != rendezvous.TransportPunch {
		t.Fatalf("punched receiver: %+v", r)
	}
	pln.Close()

	// 3. Relay: b stops answering punches (a new client whose punch
	// signals nobody reads), so the punch times out and the relay carries it.
	b2 := newEngine(t)
	pair(t, a, b2)
	c2, err := rendezvous.Dial(ctx, srv.URL(), b2.Identity(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	rt := rendezvous.RelayTransport{Client: c2}
	b2.Transports().Add(rt, DialTimeout)
	rln, err := b2.Listen(ctx, "relay:")
	if err != nil {
		t.Fatal(err)
	}
	got2 := make(chan SessionInfo, 1)
	go func() { i, _ := b2.ReceiveOnce(ctx, rln, ReceiveOptions{Dest: t.TempDir()}); got2 <- i }()
	start := time.Now()
	// a now has two peers named b; send to b2 by ID.
	info, err = a.Send(ctx, SendRequest{Text: "via relay", To: []Target{{Peer: b2.Identity().ID()}}})
	if err != nil {
		t.Fatal(err)
	}
	info, _ = a.Wait(ctx, info.ID)
	pi := info.Peers[0]
	if info.State != StateCompleted || pi.Path != rendezvous.TransportRelay {
		t.Fatalf("relay: %+v", info)
	}
	if tr := transports(pi.Fallback); len(tr) != 1 || tr[0] != rendezvous.TransportPunch {
		t.Fatalf("relay fallback: %v", tr)
	}
	if r := <-got2; r.Path != rendezvous.TransportRelay {
		t.Fatalf("relay receiver: %+v", r)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("fallback took %v; per-path timeouts not applied", d)
	}
}
