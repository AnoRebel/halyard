package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/grants"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

func TestRemoteDirectory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)

	ro, rw := t.TempDir(), t.TempDir()
	big := make([]byte, 200<<10) // many chunks with the test chunking
	rand.Read(big)
	os.MkdirAll(filepath.Join(ro, "docs"), 0o755)
	os.WriteFile(filepath.Join(ro, "docs", "big.bin"), big, 0o644)
	os.WriteFile(filepath.Join(ro, "note.txt"), []byte("hi"), 0o644)
	os.WriteFile(filepath.Join(filepath.Dir(ro), "secret.txt"), []byte("no"), 0o600)
	gro, err := b.Grants().Add(grants.Grant{Peer: a.Identity().ID(), Root: ro})
	if err != nil {
		t.Fatal(err)
	}
	grw, _ := b.Grants().Add(grants.Grant{Peer: a.Identity().ID(), Root: rw, Write: true})
	b.Grants().Add(grants.Grant{Peer: "someone-else", Root: rw, Write: true})

	audit, stop := b.Events(256)
	defer stop()
	ln, err := b.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})

	for _, mode := range []secure.Mode{secure.ModeE2E, secure.ModeTransport} {
		c, err := a.OpenRemote(ctx, "b", ln.Addr().String(), mode)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		roots, err := c.Roots()
		if err != nil || len(roots) != 2 || roots[0].Grant != gro.ID || roots[0].Write || !roots[1].Write {
			t.Fatalf("%s roots %+v %v", mode, roots, err)
		}
		es, err := c.List(gro.ID, "")
		if err != nil || len(es) != 2 || es[0].Name != "docs" || es[1].Name != "note.txt" || es[1].Size != 2 {
			t.Fatalf("%s list %+v %v", mode, es, err)
		}
		dst := filepath.Join(t.TempDir(), "got.bin")
		if _, err := c.Get(gro.ID, "docs/big.bin", dst); err != nil {
			t.Fatalf("%s get: %v", mode, err)
		}
		if got, _ := os.ReadFile(dst); !bytes.Equal(got, big) {
			t.Fatalf("%s: read bytes differ", mode)
		}
		if _, err := c.Stat(gro.ID, "../secret.txt"); !errors.Is(err, remotefs.ErrDenied) {
			t.Fatalf("%s traversal: %v", mode, err)
		}
		if _, err := c.Put(gro.ID, "x.bin", dst, false); !errors.Is(err, remotefs.ErrDenied) {
			t.Fatalf("%s write on read-only grant: %v", mode, err)
		}
		name := "in/" + string(mode) + ".bin"
		if _, err := c.Put(grw.ID, name, dst, false); err != nil {
			t.Fatalf("%s put: %v", mode, err)
		}
		if got, _ := os.ReadFile(filepath.Join(rw, name)); !bytes.Equal(got, big) {
			t.Fatalf("%s: written bytes differ", mode)
		}
		if _, err := c.Put(grw.ID, name, dst, false); !errors.Is(err, remotefs.ErrExists) {
			t.Fatalf("%s put existing: %v", mode, err)
		}
		if _, err := c.Put(grw.ID, name, filepath.Join(ro, "note.txt"), true); err != nil {
			t.Fatalf("%s overwrite: %v", mode, err)
		}
		if got, _ := os.ReadFile(filepath.Join(rw, name)); string(got) != "hi" {
			t.Fatalf("%s: overwrite left %d bytes", mode, len(got))
		}
		if _, err := c.List("not-mine", ""); !errors.Is(err, remotefs.ErrDenied) {
			t.Fatalf("%s other grant: %v", mode, err)
		}
		c.Close()
	}

	// Revocation applies to the very next request of an open session.
	c, err := a.OpenRemote(ctx, "b", ln.Addr().String(), secure.ModeE2E)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.List(gro.ID, ""); err != nil {
		t.Fatal(err)
	}
	b.Grants().Revoke(gro.ID)
	if _, err := c.List(gro.ID, ""); !errors.Is(err, grants.ErrRevoked) {
		t.Fatalf("after revoke: %v", err)
	}

	// The host saw each operation as a local audit event.
	ops := map[string]int{}
	denied := 0
	deadline := time.After(5 * time.Second)
	for ops["list"] < 6 {
		select {
		case ev := <-audit:
			if ev.Kind != events.Audit {
				continue
			}
			if ev.Peer != a.Identity().ID() {
				t.Fatalf("audit peer %q", ev.Peer)
			}
			ops[ev.Op]++
			if ev.Error != "" {
				denied++
			}
		case <-deadline:
			t.Fatalf("audit events so far: %v", ops)
		}
	}
	if ops["read"] != 2 || ops["write"] != 8 || ops["stat"] != 2 || denied < 7 {
		t.Fatalf("audit %v, %d failed", ops, denied)
	}
	// Nothing about it was written to the host's state beyond its grants.
	names, _ := os.ReadDir(b.StateDir())
	for _, n := range names {
		if n.Name() == "audit.log" || filepath.Ext(n.Name()) == ".log" {
			t.Fatalf("audit written to %s", n.Name())
		}
	}
}
