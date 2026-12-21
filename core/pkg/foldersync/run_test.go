package foldersync

import (
	"bytes"
	"context"
	"crypto/rand"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
