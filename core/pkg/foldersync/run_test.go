package foldersync

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	mrand "math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// side is one device: its store, its pair, its folder.
type side struct {
	s    *Store
	p    Pair
	root string
}

func newSides(t *testing.T, policyA, policyB string) (*side, *side) {
	t.Helper()
	mk := func(peer, id, policy string) *side {
		st, root := Open(t.TempDir()), t.TempDir()
		p, err := st.Add(Pair{ID: id, Peer: peer, Root: root, Policy: policy, Chunking: small, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return &side{st, p, p.Root}
	}
	a := mk("dev-b", "", policyA)
	return a, mk("dev-a", a.p.ID, policyB)
}

// sync runs a sync from a to b over an in-memory e2e connection.
func syncOnce(t *testing.T, a, b *side, o Options) Result {
	t.Helper()
	ca, cb := net.Pipe()
	key := bytes.Repeat([]byte{7}, 32)
	sid := []byte("sync/1:e2e:" + a.p.ID)
	done := make(chan struct{})
	go func() {
		bp, _ := b.s.Get(b.p.ID)
		b.s.Server(bp).Serve(cb, secure.ModeE2E, key, sid)
		close(done)
	}()
	c, err := remotefs.NewClient(ca, secure.ModeE2E, key, sid)
	if err != nil {
		t.Fatal(err)
	}
	c.Params = small
	if o.LocalName == "" {
		o.LocalName, o.RemoteName = "A", "B"
	}
	ap, _ := a.s.Get(a.p.ID)
	res, err := a.s.Run(context.Background(), ap, c, o)
	c.Close()
	<-done
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("file errors: %v", res.Errors)
	}
	return res
}

// tree reads a folder: path -> contents ("/" for folders).
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(filepath.Base(p), remotefs.TempPrefix) {
			t.Errorf("leftover %s", rel)
		}
		if d.IsDir() {
			out[rel] = "/"
		} else {
			b, _ := os.ReadFile(p)
			out[rel] = string(b)
		}
		return nil
	})
	return out
}

func same(t *testing.T, a, b *side) map[string]string {
	t.Helper()
	ta, tb := tree(t, a.root), tree(t, b.root)
	if len(ta) != len(tb) {
		t.Fatalf("trees differ:\nA %v\nB %v", keys(ta), keys(tb))
	}
	for k, v := range ta {
		if tb[k] != v {
			t.Fatalf("%s differs (A %d bytes, B %d bytes; A %v B %v)", k, len(v), len(tb[k]), keys(ta), keys(tb))
		}
	}
	return ta
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return string(b)
}

func TestSyncConverges(t *testing.T) {
	a, b := newSides(t, KeepBoth, KeepBoth)
	big := random(300 << 10)
	write(t, a.root, "docs/report.bin", big)
	write(t, a.root, "notes.txt", "from A")
	os.MkdirAll(filepath.Join(a.root, "empty", "deep"), 0o755)
	write(t, b.root, "photos/b.jpg", random(40<<10))
	write(t, b.root, "todo.txt", "from B")

	res := syncOnce(t, a, b, Options{})
	same(t, a, b)
	if len(res.Pushed) != 2 || len(res.Pulled) != 2 || len(res.Conflicts) != 0 {
		t.Fatalf("first sync: %+v", res)
	}
	// Nothing changed: nothing moves.
	if res := syncOnce(t, b, a, Options{}); res.Bytes != 0 || len(res.Pushed)+len(res.Pulled) != 0 {
		t.Fatalf("idle sync moved %+v", res)
	}

	// A moved file isn't sent again: its chunks are already there.
	os.Rename(filepath.Join(a.root, "docs", "report.bin"), filepath.Join(a.root, "moved.bin"))
	res = syncOnce(t, a, b, Options{})
	same(t, a, b)
	if len(res.Pushed) != 1 || len(res.Removed) != 1 || res.Bytes > 0 {
		t.Fatalf("move: %+v (bytes %d)", res, res.Bytes)
	}
	// An edit in the middle of a big file sends only the chunks around it.
	edited := big[:150<<10] + "EDIT" + big[150<<10:]
	write(t, b.root, "moved.bin", edited)
	res = syncOnce(t, a, b, Options{})
	same(t, a, b)
	if len(res.Pulled) != 1 || res.Bytes == 0 || res.Bytes > 64<<10 {
		t.Fatalf("edit moved %d bytes: %+v", res.Bytes, res)
	}
}

func touch(t *testing.T, root, rel string, sec int64) {
	t.Helper()
	tm := time.Unix(sec, 0)
	if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(rel)), tm, tm); err != nil {
		t.Fatal(err)
	}
}

func TestConflictPolicies(t *testing.T) {
	for _, tc := range []struct {
		policyA, policyB string
		want             func(t *testing.T, tr map[string]string)
	}{
		{KeepBoth, KeepBoth, func(t *testing.T, tr map[string]string) {
			// B's edit is newer: it keeps the name, A's becomes a copy.
			if tr["f.txt"] != "B edit" {
				t.Fatalf("f.txt = %q", tr["f.txt"])
			}
			copies := 0
			for k, v := range tr {
				if strings.HasPrefix(k, "f (conflict ") && strings.HasSuffix(k, " from A).txt") && v == "A edit" {
					copies++
				}
			}
			if copies != 1 {
				t.Fatalf("conflict copy missing: %v", keys(tr))
			}
		}},
		{PreferLocal, PreferRemote, func(t *testing.T, tr map[string]string) {
			if tr["f.txt"] != "A edit" || len(tr) != 1 {
				t.Fatalf("prefer-local: %v", tr)
			}
		}},
		{PreferRemote, PreferLocal, func(t *testing.T, tr map[string]string) {
			if tr["f.txt"] != "B edit" || len(tr) != 1 {
				t.Fatalf("prefer-remote: %v", tr)
			}
		}},
		{Newest, Newest, func(t *testing.T, tr map[string]string) {
			if tr["f.txt"] != "B edit" || len(tr) != 1 {
				t.Fatalf("newest: %v", tr)
			}
		}},
	} {
		t.Run(tc.policyA, func(t *testing.T) {
			a, b := newSides(t, tc.policyA, tc.policyB)
			write(t, a.root, "f.txt", "original")
			syncOnce(t, a, b, Options{})
			same(t, a, b)
			// Both edit the same file while apart.
			write(t, a.root, "f.txt", "A edit")
			touch(t, a.root, "f.txt", 2000)
			write(t, b.root, "f.txt", "B edit")
			touch(t, b.root, "f.txt", 3000)
			res := syncOnce(t, a, b, Options{})
			if len(res.Conflicts) != 1 || res.Conflicts[0] != "f.txt" || len(res.Resolved) != 1 {
				t.Fatalf("conflicts: %+v", res)
			}
			tc.want(t, same(t, a, b))
			// Resolved once: the next syncs, either way, find nothing to do.
			for _, r := range []Result{syncOnce(t, a, b, Options{}), syncOnce(t, b, a, Options{})} {
				if len(r.Conflicts)+len(r.Pushed)+len(r.Pulled) != 0 {
					t.Fatalf("conflict repeated: %+v", r)
				}
			}
		})
	}

	// Policies that would pick different winners refuse to sync.
	a, b := newSides(t, PreferLocal, PreferLocal)
	ca, cb := net.Pipe()
	go b.s.Server(b.p).Serve(cb, secure.ModeTransport, nil, []byte("x"))
	c, _ := remotefs.NewClient(ca, secure.ModeTransport, nil, []byte("x"))
	defer c.Close()
	if _, err := a.s.Run(context.Background(), a.p, c, Options{}); err == nil || !strings.Contains(err.Error(), "policies disagree") {
		t.Fatalf("mismatched policies: %v", err)
	}
}

func TestKeepBothNeverLosesAnEdit(t *testing.T) {
	a, b := newSides(t, KeepBoth, KeepBoth)
	write(t, a.root, "keep.txt", "v1")
	syncOnce(t, a, b, Options{})
	// A deletes it, B edits it: the edit comes back on A.
	os.Remove(filepath.Join(a.root, "keep.txt"))
	write(t, b.root, "keep.txt", "v2 from B")
	res := syncOnce(t, a, b, Options{})
	if tr := same(t, a, b); tr["keep.txt"] != "v2 from B" || len(res.Conflicts) != 1 {
		t.Fatalf("delete vs edit: %v %+v", tr, res)
	}
}

func TestDeletionsAndRecreation(t *testing.T) {
	a, b := newSides(t, KeepBoth, KeepBoth)
	write(t, a.root, "dir/gone.txt", "bye")
	write(t, a.root, "stay.txt", "hi")
	syncOnce(t, a, b, Options{})
	same(t, a, b)

	// Deleted on A: removed on B, folder too once empty.
	os.RemoveAll(filepath.Join(a.root, "dir"))
	res := syncOnce(t, a, b, Options{})
	tr := same(t, a, b)
	if _, ok := tr["dir/gone.txt"]; ok || len(res.Removed) != 2 {
		t.Fatalf("deletion: %v %+v", keys(tr), res)
	}
	// The tombstone keeps it gone: syncing from B (which never deleted it
	// itself) doesn't bring it back.
	for _, r := range []Result{syncOnce(t, b, a, Options{}), syncOnce(t, a, b, Options{})} {
		if len(r.Pulled)+len(r.Pushed) != 0 {
			t.Fatalf("resurrected: %+v", r)
		}
	}
	if _, ok := tree(t, b.root)["dir/gone.txt"]; ok {
		t.Fatal("resurrected on B")
	}
	// Made again on purpose later: it syncs as a new file.
	write(t, b.root, "dir/gone.txt", "back again")
	res = syncOnce(t, a, b, Options{})
	if tr := same(t, a, b); tr["dir/gone.txt"] != "back again" || len(res.Pulled) != 1 {
		t.Fatalf("recreated: %v %+v", tr, res)
	}
}

// cutConn fails once n bytes have been read through it.
type cutConn struct {
	net.Conn
	n int
}

func (c *cutConn) Read(p []byte) (int, error) {
	if c.n <= 0 {
		c.Conn.Close()
		return 0, net.ErrClosed
	}
	if len(p) > c.n {
		p = p[:c.n]
	}
	k, err := c.Conn.Read(p)
	c.n -= k
	return k, err
}

func TestInterruptedSyncResumes(t *testing.T) {
	a, b := newSides(t, KeepBoth, KeepBoth)
	data := random(400 << 10)
	write(t, b.root, "big.bin", data)
	write(t, b.root, "small.txt", "s")

	// The connection drops partway through the big file.
	ca, cb := net.Pipe()
	key := bytes.Repeat([]byte{7}, 32)
	sid := []byte("sync/1:e2e:" + a.p.ID)
	go b.s.Server(b.p).Serve(cb, secure.ModeE2E, key, sid)
	c, _ := remotefs.NewClient(&cutConn{Conn: ca, n: 200 << 10}, secure.ModeE2E, key, sid)
	c.Params = small
	if _, err := a.s.Run(context.Background(), a.p, c, Options{LocalName: "A", RemoteName: "B"}); err == nil {
		t.Fatal("cut sync succeeded")
	}
	c.Close()
	if base, _ := a.s.LoadBase(a.p.ID); len(base) != 0 {
		t.Fatalf("base saved after a failed run: %v", base)
	}
	if _, err := os.Stat(filepath.Join(a.root, "big.bin")); err == nil {
		t.Fatal("a partial file appeared under its name")
	}

	// Back online: the run completes, without the chunks that already came.
	res := syncOnce(t, a, b, Options{})
	same(t, a, b)
	if res.Bytes >= int64(len(data)) || res.Bytes == 0 {
		t.Fatalf("resumed run moved %d of %d bytes", res.Bytes, len(data))
	}
}

func TestDryRun(t *testing.T) {
	a, b := newSides(t, KeepBoth, KeepBoth)
	write(t, a.root, "x.txt", "x")
	syncOnce(t, a, b, Options{})
	write(t, a.root, "new.txt", "n")
	write(t, b.root, "theirs.txt", "t")
	os.Remove(filepath.Join(a.root, "x.txt"))
	before, beforeB := tree(t, a.root), tree(t, b.root)
	baseBefore, _ := a.s.LoadBase(a.p.ID)
	res := syncOnce(t, a, b, Options{DryRun: true})
	if !res.DryRun || len(res.Pushed) != 1 || len(res.Pulled) != 1 || len(res.Removed) != 1 {
		t.Fatalf("plan: %+v", res)
	}
	after, afterB := tree(t, a.root), tree(t, b.root)
	baseAfter, _ := a.s.LoadBase(a.p.ID)
	if len(after) != len(before) || len(afterB) != len(beforeB) || len(baseAfter) != len(baseBefore) || res.Bytes != 0 {
		t.Fatal("dry run changed something")
	}
}

// TestUnstableTransport: two folders with many changes on both sides sync
// over a connection that drops after a random amount of data, again and
// again; retrying until a run completes leaves them byte-identical.
func TestUnstableTransport(t *testing.T) {
	a, b := newSides(t, KeepBoth, KeepBoth)
	rnd := mrand.New(mrand.NewPCG(7, 7))
	for i := range 12 {
		write(t, a.root, fmt.Sprintf("a/%02d.bin", i), random(rnd.IntN(200<<10)+1))
		write(t, b.root, fmt.Sprintf("b/%02d.bin", i), random(rnd.IntN(200<<10)+1))
	}
	write(t, a.root, "both.txt", "base")
	syncUntil(t, a, b, rnd)
	same(t, a, b)

	// Edits, deletions, a move and a conflict, then the same again.
	write(t, a.root, "a/03.bin", random(150<<10))
	os.Remove(filepath.Join(b.root, "a", "05.bin"))
	os.Rename(filepath.Join(b.root, "b", "07.bin"), filepath.Join(b.root, "moved.bin"))
	write(t, a.root, "both.txt", "edited on A")
	touch(t, a.root, "both.txt", 2000)
	write(t, b.root, "both.txt", "edited on B")
	touch(t, b.root, "both.txt", 3000)
	syncUntil(t, a, b, rnd)
	tr := same(t, a, b)
	if tr["both.txt"] != "edited on B" {
		t.Fatalf("conflict: %q", tr["both.txt"])
	}
	if _, ok := tr["a/05.bin"]; ok {
		t.Fatal("deletion lost")
	}
}

// syncUntil runs syncs from a over a connection that breaks after a random
// number of bytes, until one completes (at most 60 tries).
func syncUntil(t *testing.T, a, b *side, rnd *mrand.Rand) {
	t.Helper()
	key := bytes.Repeat([]byte{7}, 32)
	sid := []byte("sync/1:e2e:" + a.p.ID)
	for try := range 60 {
		ca, cb := net.Pipe()
		done := make(chan struct{})
		go func() {
			b.s.Server(b.p).Serve(cb, secure.ModeE2E, key, sid)
			cb.Close()
			close(done)
		}()
		limit := rnd.IntN(400<<10) + 4<<10
		if try >= 40 {
			limit = 1 << 40 // the network got better
		}
		c, err := remotefs.NewClient(&cutConn{Conn: ca, n: limit}, secure.ModeE2E, key, sid)
		if err != nil {
			t.Fatal(err)
		}
		c.Params = small
		ap, _ := a.s.Get(a.p.ID)
		res, err := a.s.Run(context.Background(), ap, c, Options{LocalName: "A", RemoteName: "B"})
		c.Close()
		ca.Close()
		<-done
		if err == nil && len(res.Errors) == 0 {
			t.Logf("in sync after %d tries", try+1)
			return
		}
	}
	t.Fatal("never completed")
}

func TestServerHonoursThePairRecord(t *testing.T) {
	_, b := newSides(t, KeepBoth, KeepBoth)
	b.s.Update(b.p.ID, func(q *Pair) { q.Exclude = []string{"secret"} })
	write(t, b.root, "secret/key.txt", "s")
	write(t, b.root, "open.txt", "o")
	ca, cb := net.Pipe()
	go b.s.Server(b.p).Serve(cb, secure.ModeTransport, nil, []byte("x"))
	c, _ := remotefs.NewClient(ca, secure.ModeTransport, nil, []byte("x"))
	defer c.Close()
	// Excluded paths can't be reached, and listings leave them out.
	if _, err := c.Stat(b.p.ID, "secret/key.txt"); !errors.Is(err, remotefs.ErrDenied) {
		t.Fatalf("excluded stat: %v", err)
	}
	if err := c.Mkdir(b.p.ID, "secret/new"); !errors.Is(err, remotefs.ErrDenied) {
		t.Fatalf("excluded mkdir: %v", err)
	}
	if es, err := c.List(b.p.ID, ""); err != nil || len(es) != 1 || es[0].Name != "open.txt" {
		t.Fatalf("list: %v %v", es, err)
	}
	// Turned off: nothing more, on the same connection.
	b.s.Update(b.p.ID, func(q *Pair) { q.Enabled = false })
	if _, err := c.Stat(b.p.ID, "open.txt"); err == nil {
		t.Fatal("stat on a disabled pair succeeded")
	}
	if err := c.Remove(b.p.ID, "open.txt"); err == nil {
		t.Fatal("remove on a disabled pair succeeded")
	}
	if _, err := os.Stat(filepath.Join(b.root, "open.txt")); err != nil {
		t.Fatal(err)
	}
	if err := c.Call("commit", commitMsg{Base: Base{}}, nil); err == nil {
		t.Fatal("commit on a disabled pair succeeded")
	}
	// The same pair ID, now for another device: this connection gets nothing.
	b.s.Update(b.p.ID, func(q *Pair) { q.Enabled, q.Peer = true, "another-device" })
	if _, err := c.Stat(b.p.ID, "open.txt"); !errors.Is(err, remotefs.ErrDenied) {
		t.Fatalf("stat after the pair moved to another device: %v", err)
	}
}
