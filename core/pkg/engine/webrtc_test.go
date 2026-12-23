package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
)

// A file crosses a WebRTC data channel (offer and answer through the
// rendezvous server) byte-identically, in transport mode too: the data
// channel's DTLS protects it, and the handshake binds to its fingerprints.
func TestWebRTCTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	srv := rvstub.New(rvstub.Options{})
	defer srv.Close()
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	for _, e := range []*Engine{a, b} {
		c, err := rendezvous.Dial(ctx, srv.URL(), e.Identity(), "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		// More than DialTimeout: under the race detector on a loaded machine,
		// ICE alone can take longer than the 10 seconds a real dial gets.
		e.Transports().Add(rendezvous.NewWebRTC(c), 30*time.Second)
	}
	ln, err := b.Listen(ctx, rendezvous.TransportWebRTC+":")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	dest := t.TempDir()
	go b.Receive(ctx, ln, ReceiveOptions{Dest: dest})

	src, data := randomFile(t, 3<<20)
	for _, mode := range []string{"e2e", "transport"} {
		start := time.Now()
		info, err := a.Send(ctx, SendRequest{Paths: []string{src}, Mode: mode,
			To: []Target{{Peer: "b", Addr: rendezvous.TransportWebRTC + ":" + b.Identity().ID()}}})
		if err != nil {
			t.Fatal(err)
		}
		final, _ := a.Wait(ctx, info.ID)
		if final.State != StateCompleted || final.Peers[0].Path != rendezvous.TransportWebRTC {
			t.Fatalf("%s: %+v", mode, final)
		}
		out, _ := os.ReadFile(filepath.Join(dest, "big.bin"))
		if !bytes.Equal(out, data) {
			t.Fatalf("%s: received file differs", mode)
		}
		t.Logf("%s: %v", mode, time.Since(start))
		os.Remove(filepath.Join(dest, "big.bin"))
	}
}
