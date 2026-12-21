package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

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
