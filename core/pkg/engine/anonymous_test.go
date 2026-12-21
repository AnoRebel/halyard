package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/zalando/go-keyring"
)

// TestAnonymousLeavesNothing: an anonymous engine pairs, sends a file and
// closes; nothing it used is left on disk or in the keychain.
func TestAnonymousLeavesNothing(t *testing.T) {
	keyring.MockInit()
	parent := t.TempDir()
	a, err := New(Config{StateDir: parent, Anonymous: true, Chunking: small})
	if err != nil {
		t.Fatal(err)
	}
	if a.StateDir() == parent || filepath.Dir(a.StateDir()) != parent {
		t.Fatalf("state dir %s is not a fresh folder inside %s", a.StateDir(), parent)
	}
	b := newEngine(t)
	pair(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	dest := t.TempDir()
	go b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest})
	src := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(src, []byte("anonymous hello"), 0o644)
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != StateCompleted {
		t.Fatalf("send: %+v", f)
	}
	id := a.Identity().ID()
	a.Close()

	if left, _ := os.ReadDir(parent); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if _, err := keyring.Get("halyard", "device-key-"+id[:16]); err == nil {
		t.Fatal("anonymous key went to the keychain")
	}
	// A second anonymous engine is someone else.
	c, err := New(Config{Anonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Identity().ID() == id {
		t.Fatal("anonymous identity was reused")
	}
}

// TestAnonymousResumeThenForget: an anonymous session that fails resumes in
// the same run, and its saved state is deleted once it completes or is
// cancelled.
func TestAnonymousResumeThenForget(t *testing.T) {
	a, err := New(Config{StateDir: t.TempDir(), Anonymous: true, Chunking: small})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := newEngine(t)
	pair(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	addr := ln.Addr().String()
	ln.Close()
	saved := func(sid string) bool {
		_, err := os.Stat(filepath.Dir(transfer.OutboxFile(a.StateDir(), sid, "x")))
		return err == nil
	}
	send := func() string {
		info, err := a.Send(ctx, SendRequest{Text: "hi", To: []Target{{Peer: "b", Addr: addr}}})
		if err != nil {
			t.Fatal(err)
		}
		if f, _ := a.Wait(ctx, info.ID); f.State != StateFailed {
			t.Fatalf("want failed, got %+v", f)
		}
		if !saved(info.ID) {
			t.Fatal("a failed session must keep its state to resume")
		}
		return info.ID
	}

	sid := send()
	ln, err = b.Listen(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	go b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	if _, err := a.Resume(ctx, sid); err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, sid); f.State != StateCompleted {
		t.Fatalf("resume: %+v", f)
	}
	if saved(sid) {
		t.Fatal("a completed anonymous session kept its state")
	}

	ln.Close()
	sid = send()
	if err := a.Cancel(sid); err != nil {
		t.Fatal(err)
	}
	if saved(sid) {
		t.Fatal("a cancelled anonymous session kept its state")
	}
}
