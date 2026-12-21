package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

type overlayFunc func(context.Context) ([]discovery.Peer, error)

func (f overlayFunc) Peers(ctx context.Context) ([]discovery.Peer, error) { return f(ctx) }

// GET /v1/peers lists a paired device's connections and measures them as
// asked; POST /v1/peers/{id}/test runs a speed test.
func TestPeerConnectionsThroughAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	other, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ln, err := other.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	src := overlayFunc(func(context.Context) ([]discovery.Peer, error) {
		return []discovery.Peer{{Name: "o-host", Source: discovery.SourceTailscale,
			Endpoints: []transport.Endpoint{{Transport: "tailscale", Addr: ln.Addr().String()}}}}, nil
	})
	e, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true, Overlays: []engine.OverlaySource{src}})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	pln, err := transport.Loopback{}.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	o, _ := other.PairOffer(time.Minute)
	errc := make(chan error, 1)
	go func() { _, err := other.PairAccept(ctx, pln, o, "e"); errc <- err }()
	if _, err := e.PairJoin(ctx, pln.Addr().String(), o.Code, "o"); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	pln.Close()
	go other.Receive(ctx, ln, engine.ReceiveOptions{Dest: t.TempDir()})

	dln, info, err := Listen(DefaultEndpoint(e.StateDir()), false)
	if err != nil {
		t.Fatal(err)
	}
	go Serve(ctx, e, dln, info)
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(filepath.Join(e.StateDir(), InfoFile)); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	c, err := Connect(ctx, e.StateDir())
	if err != nil {
		t.Fatal(err)
	}

	ps, err := c.Peers(ctx, PeersQuery{Sources: []string{"tailscale"}, NoLatency: true})
	if err != nil || len(ps) != 1 || len(ps[0].Connections) != 1 || ps[0].Connections[0].Measurement != nil {
		t.Fatalf("latency=0: %+v %v", ps, err)
	}
	ps, err = c.Peers(ctx, PeersQuery{Sources: []string{"tailscale"}})
	if err != nil || len(ps) != 1 || len(ps[0].Connections) != 1 {
		t.Fatalf("peers: %+v %v", ps, err)
	}
	if m := ps[0].Connections[0].Measurement; ps[0].Connections[0].Name != "tailscale" || m == nil || m.LatencyMs <= 0 || m.Bytes != 0 {
		t.Fatalf("latency by default: %+v", ps[0].Connections[0])
	}

	res, err := c.TestPeer(ctx, "o", "tailscale", true)
	if err != nil || len(res) != 1 || res[0].Measurement == nil || res[0].Measurement.Bytes <= 0 {
		t.Fatalf("test: %+v %v", res, err)
	}
	var se *StatusError
	if _, err := c.TestPeer(ctx, "o", "relay", true); !errors.As(err, &se) || se.Code != 400 {
		t.Fatalf("unknown connection: %v", err)
	}
	if _, err := c.TestPeer(ctx, "nobody", "", false); !errors.As(err, &se) || se.Code != 404 {
		t.Fatalf("unknown device: %v", err)
	}

	// Every result above is kept: the listing's latency and the speed test.
	h, err := c.PeerHistory(ctx, "o")
	if err != nil || len(h) < 2 {
		t.Fatalf("history: %+v %v", h, err)
	}
	if last := h[len(h)-1]; last.Connection != "tailscale" || last.LatencyMs <= 0 || last.BytesPerS <= 0 {
		t.Fatalf("newest entry is not the speed test: %+v", last)
	}
	if _, err := c.PeerHistory(ctx, "nobody"); !errors.As(err, &se) || se.Code != 404 {
		t.Fatalf("history of an unknown device: %v", err)
	}
	if err := c.RemovePeer(ctx, "o"); err != nil {
		t.Fatalf("unpair: %v", err)
	}
	if _, err := c.PeerHistory(ctx, "o"); !errors.As(err, &se) || se.Code != 404 {
		t.Fatalf("still paired after unpairing: %v", err)
	}
	if err := c.RemovePeer(ctx, "o"); !errors.As(err, &se) || se.Code != 404 {
		t.Fatalf("unpairing twice: %v", err)
	}
}
