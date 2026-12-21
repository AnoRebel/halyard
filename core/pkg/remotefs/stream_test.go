package remotefs

import (
	"bytes"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

var small = chunk.Params{Polynomial: chunk.DefaultPolynomial, Min: 1 << 10, Avg: 4 << 10, Max: 16 << 10}

// serve starts a server on one end of a pipe for root; it counts the
// chunks it sends.
func serve(t *testing.T, root string, serverKey []byte) (*Client, func() int) {
	t.Helper()
	cc, sc := net.Pipe()
	sid := []byte("fs/1:e2e:test")
	s := &Server{Params: small,
		Roots: func() ([]Root, error) { return []Root{{Grant: "g"}}, nil },
		Open:  func(string, bool) (*Dir, error) { return OpenDir(root) },
		Audit: func(op, _, _ string, err error) {},
	}
	st := make(chan *stream, 1)
	go func() {
		ss, _ := newStream(sc, secure.ModeE2E, serverKey, sid, false)
		st <- ss
		for {
			f, err := ss.w.Recv()
			if err != nil {
				return
			}
			var r req
			f.Decode(&r)
			if err := s.handle(ss, f.Kind, r); err != nil {
				ss.fail(err)
			}
		}
	}()
	ss := <-st
	c, err := NewClient(cc, secure.ModeE2E, bytes.Repeat([]byte{1}, 32), sid)
	if err != nil {
		t.Fatal(err)
	}
	c.Params = small
	t.Cleanup(func() { c.Close() })
	return c, func() int { return int(ss.sent) }
}

func TestSealedAndResumed(t *testing.T) {
	root, dst := t.TempDir(), t.TempDir()
	data := make([]byte, 120<<10)
	rand.Read(data)
	os.WriteFile(filepath.Join(root, "f.bin"), data, 0o644)

	// Chunks are sealed: a server with another key can't be read.
	bad, _ := serve(t, root, bytes.Repeat([]byte{2}, 32))
	if _, err := bad.Get("g", "f.bin", filepath.Join(dst, "x")); err == nil {
		t.Fatal("read with mismatched keys")
	}

	c, sent := serve(t, root, bytes.Repeat([]byte{1}, 32))
	cs, _ := Chunks(bytes.NewReader(data), small)
	if len(cs) < 6 {
		t.Fatalf("only %d chunks", len(cs))
	}
	// An earlier read was interrupted after the first half of the chunks.
	d, _ := OpenDir(dst)
	defer d.Close()
	part, _, _ := d.Part("f.bin", ContentID(cs))
	var half int
	for _, ch := range cs[:len(cs)/2] {
		half += ch.Size
	}
	part.WriteAt(data[:half], 0)
	part.Close()

	if _, err := c.Get("g", "f.bin", filepath.Join(dst, "f.bin")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "f.bin")); !bytes.Equal(got, data) {
		t.Fatal("bytes differ")
	}
	if n := sent(); n != len(cs)-len(cs)/2 {
		t.Fatalf("sent %d chunks, want only the %d missing", n, len(cs)-len(cs)/2)
	}
	if left, _ := filepath.Glob(filepath.Join(dst, TempPrefix+"*")); len(left) != 0 {
		t.Fatalf("part files left: %v", left)
	}
}
