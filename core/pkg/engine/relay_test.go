package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
)

// TestRelayOnly: an e2e session crosses the relay byte-identical, and the
// relay never carries the plaintext; a transport-mode session is refused
// before any byte reaches the relay.
func TestRelayOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
		defer c.Close()
		e.Transports().Add(rendezvous.RelayTransport{Client: c}, DialTimeout)
	}

	ln, err := b.Listen(ctx, "relay:")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	got := make(chan SessionInfo, 1)
	go func() { i, _ := b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest}); got <- i }()

	const marker = "HALYARD-PLAINTEXT-MARKER "
	data := []byte(strings.Repeat(marker, 20_000)) // 500 KB, readable if leaked
	src := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(src, data, 0o644)
	to := []Target{{Peer: "b", Addr: "relay:" + b.Identity().ID()}}
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: to, NoCompression: true})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != StateCompleted || f.Path != "relay" {
		t.Fatalf("sender: %+v", f)
	}
	if ri := <-got; ri.State != StateCompleted || ri.Path != "relay" {
		t.Fatalf("receiver: %+v", ri)
	}
	if out, _ := os.ReadFile(filepath.Join(dest, "secret.txt")); !bytes.Equal(out, data) {
		t.Fatal("received file differs")
	}
	carried := srv.Carried()
	total := 0
	for _, f := range carried {
		total += len(f)
		if bytes.Contains(f, []byte("PLAINTEXT-MARKER")) {
			t.Fatal("the relay carried plaintext")
		}
	}
	if total < len(data) {
		t.Fatalf("relay carried %d bytes for a %d-byte file", total, len(data))
	}

	// transport mode may not use a relay: refused, nothing sent.
	info, err = a.Send(ctx, SendRequest{Text: "not e2e", Mode: "transport", To: to})
	if err == nil {
		info, _ = a.Wait(ctx, info.ID)
		if info.State == StateCompleted {
			t.Fatal("transport-mode session went through the relay")
		}
		err = errorString(info.Peers[0].Error)
	}
	if !strings.Contains(err.Error(), "relay") {
		t.Fatalf("refusal does not explain itself: %v", err)
	}
	if n := len(srv.Carried()); n != len(carried) {
		t.Fatalf("relay carried %d frames for a refused session", n-len(carried))
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }
