package engine

import (
	"context"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// threeWays pairs a with b, reachable three ways: found on an overlay
// (tailscale), at its saved address (manual), and through the relay. mDNS
// (lan) can't run in CI, so the overlay stands in for a discovery source.
func threeWays(t *testing.T, ctx context.Context) (a, b *Engine) {
	t.Helper()
	srv := rvstub.New(rvstub.Options{})
	t.Cleanup(srv.Close)
	b = newEngine(t)
	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts := sourceFunc(func(context.Context) ([]discovery.Peer, error) {
		return []discovery.Peer{{Name: "b-host", Source: discovery.SourceTailscale,
			Endpoints: []transport.Endpoint{{Transport: "tailscale", Addr: ln.Addr().String()}}}}, nil
	})
	a, err = New(Config{StateDir: t.TempDir(), FileKeyStore: true, Chunking: small, Overlays: []OverlaySource{ts}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	pair(t, a, b)
	for _, e := range []*Engine{a, b} {
		c, err := rendezvous.Dial(ctx, srv.URL(), e.Identity(), "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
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
	return a, b
}

func TestConnectionsMeasure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a, _ := threeWays(t, ctx)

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

	// Listing again with latency only (as the app's panels do) keeps each
	// connection's speed from the test above.
	views, err := a.Peers(ctx, PeersOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b := views[slices.IndexFunc(views, func(v PeerView) bool { return v.Name == "b" })]
	pc, err := a.WithConnections(ctx, b, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range pc.Connections {
		if _, ok := paths[c.Name]; ok && (c.Measurement == nil || c.Measurement.BytesPerS == 0) {
			t.Fatalf("%s lost its speed in a latency-only listing: %+v", c.Name, c.Measurement)
		}
	}
}

func TestSendVia(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a, _ := threeWays(t, ctx)
	for via, path := range map[string]string{"relay": "relay", "manual": "lan", "tailscale": "tailscale"} {
		info, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Via: via}}})
		if err != nil {
			t.Fatal(via, err)
		}
		if f, _ := a.Wait(ctx, info.ID); f.State != StateCompleted || f.Path != path {
			t.Fatalf("via %s: %+v", via, f)
		}
	}
	_, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Via: "netbird"}}})
	if err == nil || !strings.Contains(err.Error(), "manual") || !strings.Contains(err.Error(), "relay") {
		t.Fatalf("unknown connection: %v", err)
	}
	if _, err := a.Send(ctx, SendRequest{Text: "hi", Mode: "transport", To: []Target{{Peer: "b", Via: "relay"}}}); err == nil {
		t.Fatal("a transport-mode session was let onto the relay")
	}
	if _, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Via: "relay", Source: "tailscale"}}}); err == nil {
		t.Fatal("via combined with a source")
	}

	// The saved address goes dead: a send via manual fails rather than
	// falling back to the relay or the overlay.
	p, _ := a.peers.Find("b")
	p.Addrs = []string{"lan:127.0.0.1:9"}
	a.peers.Put(p)
	info, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Via: "manual"}}})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != StateFailed || f.Path == "relay" || f.Path == "tailscale" {
		t.Fatalf("dead manual: %+v", f)
	}
}

func TestMeasureCacheKeepsSpeed(t *testing.T) {
	var c measureCache
	now := time.Now()
	c.put("p/lan", Measurement{LatencyMs: 2, BytesPerS: 9e7, Bytes: 1, Ms: 1, At: now.Add(-time.Minute)})
	c.put("p/lan", Measurement{LatencyMs: 1, At: now}) // a later latency-only listing
	if m := c.get("p/lan"); m == nil || m.LatencyMs != 1 || m.BytesPerS != 9e7 {
		t.Fatalf("latency-only listing lost the speed: %+v", m)
	}
	// The kept speed expires on its own clock, however often latency is refreshed.
	c.put("p/lan", Measurement{LatencyMs: 2, BytesPerS: 9e7, At: now.Add(-measureTTL - time.Second)})
	c.put("p/lan", Measurement{LatencyMs: 1, At: now})
	if m := c.get("p/lan"); m == nil || m.BytesPerS != 0 || m.LatencyMs != 1 {
		t.Fatalf("stale speed kept: %+v", m)
	}
}
