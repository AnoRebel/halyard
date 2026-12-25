package engine

import (
	"bytes"
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

var small = chunk.Params{Polynomial: chunk.DefaultPolynomial, Min: 1 << 10, Avg: 4 << 10, Max: 16 << 10}

func newEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := New(Config{StateDir: t.TempDir(), FileKeyStore: true, Chunking: small})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func TestNewRequiresStateDir(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected error for empty StateDir")
	}
}

func TestIndependentEngines(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	if a.StateDir() == b.StateDir() || a.Identity().ID() == b.Identity().ID() {
		t.Fatal("engines share state")
	}
}

func TestSessionsNewestFirst(t *testing.T) {
	e := newEngine(t)
	for _, id := range []string{"c", "a", "d", "b"} {
		if _, err := e.register(SessionInfo{ID: id, State: StateRunning}, func() {}); err != nil {
			t.Fatal(err)
		}
	}
	for range 20 { // the order must not change from one call to the next
		var ids string
		for _, s := range e.Sessions() {
			ids += s.ID
		}
		if ids != "bdac" {
			t.Fatal(ids)
		}
	}
}

// pair pairs a and b over loopback, naming each other "a" and "b".
func pair(t *testing.T, a, b *Engine) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ln, err := transport.Loopback{}.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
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

func TestPairSendReceive(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	src := filepath.Join(t.TempDir(), "photo.raw")
	data := make([]byte, 120_000)
	r := rand.New(rand.NewPCG(1, 1))
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	os.WriteFile(src, data, 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	dest := t.TempDir()
	got := make(chan SessionInfo, 1)
	go func() {
		i, err := b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest})
		if err != nil {
			t.Error(err)
		}
		got <- i
	}()
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	final, _ := a.Wait(ctx, info.ID)
	if final.State != StateCompleted || final.Peers[0].State != StateCompleted {
		t.Fatalf("sender: %+v", final)
	}
	ri := <-got
	if ri.State != StateCompleted || ri.Mode != "e2e" {
		t.Fatalf("receiver: %+v", ri)
	}
	out, _ := os.ReadFile(filepath.Join(dest, "photo.raw"))
	if !bytes.Equal(out, data) {
		t.Fatal("received file differs")
	}
	if len(a.Sessions()) != 1 || a.Sessions()[0].State != StateCompleted {
		t.Fatalf("sessions: %+v", a.Sessions())
	}
}

func TestUnreachableThenResume(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Reserve an address with nobody listening.
	ln, _ := b.Listen(ctx, "")
	addr := ln.Addr().String()
	ln.Close()
	info, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Addr: addr}}})
	if err != nil {
		t.Fatal(err)
	}
	if info.Text == nil || info.Text.Data != "hi" {
		t.Fatalf("a text send's info has no text: %+v", info.Text) // clients label it by this
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != StateFailed || !strings.Contains(f.Error, "cannot reach") {
		t.Fatalf("want failed and why, got %+v", f)
	}

	// A fresh engine on the same state (restart) still lists it as resumable.
	a.Close()
	a2, err := New(Config{StateDir: a.StateDir(), FileKeyStore: true, Chunking: small})
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Close()
	if s := a2.Sessions(); len(s) != 1 || s[0].State != StatePaused || s[0].ID != info.ID || s[0].Text == nil {
		t.Fatalf("after restart: %+v", s)
	}
	ln, err = b.Listen(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan SessionInfo, 1)
	go func() { i, _ := b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: t.TempDir()}); got <- i }()
	if _, err := a2.Resume(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if f, _ := a2.Wait(ctx, info.ID); f.State != StateCompleted {
		t.Fatalf("resume: %+v", f)
	}
	if ri := <-got; ri.Text == nil || ri.Text.Data != "hi" {
		t.Fatalf("text: %+v", ri)
	}
	if s := a2.Sessions(); s[0].State != StateCompleted {
		t.Fatalf("%+v", s)
	}
}

func TestUnpairedAndUnencryptedRefused(t *testing.T) {
	a, b, stranger := newEngine(t), newEngine(t), newEngine(t)
	pair(t, a, b)
	// stranger knows b's key only if paired: pair stranger→b one-sidedly by
	// copying b into stranger's store.
	pb, _ := a.Paired().Find("b")
	stranger.Paired().Put(pb)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	addr := ln.Addr().String()

	info, _ := stranger.Send(ctx, SendRequest{Text: "x", To: []Target{{Peer: "b", Addr: addr}}})
	if f, _ := stranger.Wait(ctx, info.ID); f.State != StateFailed {
		t.Fatalf("unpaired sender accepted: %+v", f)
	}
	info, _ = a.Send(ctx, SendRequest{Text: "x", Mode: "none", To: []Target{{Peer: "b", Addr: addr}}})
	if f, _ := a.Wait(ctx, info.ID); f.State != StateDeclined {
		t.Fatalf("unencrypted session accepted without opt-in: %+v", f)
	}
}

func TestWrongPairingCode(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ln, _ := transport.Loopback{}.Listen(ctx, "")
	o, _ := b.PairOffer(time.Minute)
	go b.PairAccept(ctx, ln, o, "")
	if _, err := a.PairJoin(ctx, ln.Addr().String(), "0000-0000", ""); err == nil {
		t.Fatal("wrong code paired")
	}
	if ps, _ := a.Paired().List(); len(ps) != 0 {
		t.Fatal("peer stored after failed pairing")
	}
}

func TestPauseUnblocksSilentPeer(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// A listener that accepts and never answers.
	ln, _ := transport.Loopback{}.Listen(ctx, "")
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	info, err := a.Send(ctx, SendRequest{Text: "x", To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	done := make(chan error, 1)
	go func() { done <- a.Pause(info.ID) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Pause hung on a silent peer")
	}
	if s := a.Sessions(); s[0].State != StatePaused {
		t.Fatalf("%+v", s)
	}
}
