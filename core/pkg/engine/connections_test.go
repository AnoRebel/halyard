package engine

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// One paired peer reachable three ways: found on an overlay (tailscale), at
// its saved address (manual), and through the relay. mDNS (lan) can't run
// in CI, so the overlay stands in for a discovery source.
func TestConnectionsMeasure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	srv := rvstub.New(rvstub.Options{})
	defer srv.Close()

	b := newEngine(t)
	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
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
	for _, e := range []*Engine{a, b} {
		c, err := rendezvous.Dial(ctx, srv.URL(), e.Identity(), "")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		e.Transports().Add(rendezvous.RelayTransport{Client: c}, DialTimeout)
	}
	rln, err := b.Listen(ctx, "relay:")
	if err != nil {
		t.Fatal(err)
	}
	go b.ReceiveOn(ctx, []net.Listener{ln, rln}, ReceiveOptions{Dest: t.TempDir()})
	p, _ := a.peers.Find("b")
	p.Addrs = []string{"lan:" + ln.Addr().String()}
	if err := a.peers.Put(p); err != nil {
		t.Fatal(err)
	}

	cs, err := a.Connections(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range cs {
		names = append(names, c.Name)
		if c.Measurement != nil {
			t.Fatalf("measured before any test: %+v", c)
		}
	}
	for _, want := range []string{"tailscale", "manual", "relay"} {
		if !slices.Contains(names, want) {
			t.Fatalf("connections %v lack %s", names, want)
		}
	}

	// One connection only: the others stay unmeasured.
	one, err := a.Measure(ctx, "b", "manual", false)
	if err != nil || len(one) != 1 || one[0].Error != "" || one[0].Measurement.Path != "lan" {
		t.Fatalf("manual: %+v %v", one, err)
	}
	if _, err := a.Measure(ctx, "b", "netbird", false); err == nil {
		t.Fatal("measured a connection b doesn't have")
	}

	// All of them, with speed: each answers over its own path, and the
	// bursts run one after another.
	all, err := a.Measure(ctx, "b", "", true)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{"tailscale": "tailscale", "manual": "lan", "relay": "relay"}
	var done []*Measurement
	for _, r := range all {
		m := r.Measurement
		if want, ok := paths[r.Connection]; ok && (r.Error != "" || m == nil || m.Path != want || m.LatencyMs <= 0 || m.Bytes <= 0) {
			t.Fatalf("%s: %+v", r.Connection, r)
		}
		if m != nil {
			done = append(done, m)
		}
	}
	slices.SortFunc(done, func(x, y *Measurement) int { return x.At.Compare(y.At) })
	for i := 1; i < len(done); i++ {
		if gap := done[i].At.Sub(done[i-1].At); gap < time.Duration(done[i-1].Ms)*time.Millisecond {
			t.Fatalf("bursts overlapped: %s started %s after %s, whose burst took %d ms", done[i].Path, gap, done[i-1].Path, done[i-1].Ms)
		}
	}

	// The results are kept for Connections.
	cs, _ = a.Connections(ctx, "b")
	for _, c := range cs {
		i := slices.IndexFunc(all, func(r ConnectionResult) bool { return r.Connection == c.Name })
		if _, ok := paths[c.Name]; ok && (c.Measurement == nil || !c.Measurement.At.Equal(all[i].Measurement.At)) {
			t.Fatalf("%s not cached: %+v", c.Name, c.Measurement)
		}
	}
}
