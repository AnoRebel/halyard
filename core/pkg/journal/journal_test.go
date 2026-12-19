package journal

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/merkle"
)

var params = chunk.Params{Polynomial: chunk.DefaultPolynomial, Min: 1 << 10, Avg: 4 << 10, Max: 16 << 10}

type src struct {
	path string
	data []byte
}

// build makes a manifest and the raw chunks for the given files.
func build(t *testing.T, sid string, files []src) (*manifest.Manifest, [][]byte) {
	t.Helper()
	m := &manifest.Manifest{SchemaVersion: 1, SessionID: sid, Mode: "e2e",
		Recipients: []manifest.Party{{ID: "r"}},
		Chunking:   manifest.Chunking{Algorithm: "rabin", Polynomial: params.Polynomial, Min: params.Min, Avg: params.Avg, Max: params.Max}}
	var raws [][]byte
	mt := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC).UnixNano()
	for _, f := range files {
		if f.data == nil {
			m.Files = append(m.Files, manifest.File{Path: f.path, Type: "dir", Mode: 0o755})
			continue
		}
		e := manifest.File{Path: f.path, Type: "file", Size: int64(len(f.data)), Mode: 0o640, MTime: mt, FirstChunk: len(m.Chunks)}
		c, err := chunk.New(bytes.NewReader(f.data), params)
		if err != nil {
			t.Fatal(err)
		}
		for {
			b, err := c.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			raws = append(raws, append([]byte(nil), b...))
			m.Chunks = append(m.Chunks, manifest.Chunk{Hash: merkle.HashChunk(b), Size: len(b)})
			e.ChunkCount++
		}
		m.Files = append(m.Files, e)
		m.TotalSize += e.Size
	}
	var hs [][]byte
	for _, c := range m.Chunks {
		hs = append(hs, c.Hash)
	}
	m.MerkleRoot = merkle.Root(hs)
	return m, raws
}

func randBytes(n int, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func files() []src {
	return []src{{"docs", nil}, {"docs/a.bin", randBytes(50000, 1)}, {"empty.txt", []byte{}}, {"b.txt", []byte("hello")}}
}

func TestReceiveAndFinalize(t *testing.T) {
	state, dest := t.TempDir(), t.TempDir()
	m, raws := build(t, "s1", files())
	j, err := Create(state, dest, m)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(raws) - 1; i >= 0; i-- { // out of order
		if err := j.WriteChunk(i, raws[i]); err != nil {
			t.Fatal(err)
		}
		j.WriteChunk(i, raws[i]) // duplicate is harmless
	}
	if _, err := os.Stat(filepath.Join(dest, "docs/a.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("file visible before finalize")
	}
	out, err := j.Finalize(CollisionRename)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files() {
		if f.data == nil {
			continue
		}
		got, err := os.ReadFile(filepath.Join(dest, f.path))
		if err != nil || !bytes.Equal(got, f.data) {
			t.Fatalf("%s differs: %v", f.path, err)
		}
	}
	fi, _ := os.Stat(filepath.Join(dest, "docs/a.bin"))
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o640|0o200 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	if !fi.ModTime().Equal(time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatal("mtime not restored")
	}
	if _, err := os.Stat(filepath.Join(dest, PartDir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("part dir left behind")
	}
	if ids, _ := List(state); len(ids) != 0 {
		t.Fatal("journal left behind")
	}
	if out[1] != "docs/a.bin" {
		t.Fatalf("paths %v", out)
	}
}

func TestCollisionPolicies(t *testing.T) {
	for _, tc := range []struct {
		policy  Collision
		path    string
		oldKept bool
	}{
		{CollisionRename, "b (1).txt", true},
		{CollisionOverwrite, "b.txt", false},
		{CollisionSkip, "", true},
	} {
		state, dest := t.TempDir(), t.TempDir()
		os.WriteFile(filepath.Join(dest, "b.txt"), []byte("old"), 0o644)
		m, raws := build(t, "s", []src{{"b.txt", []byte("new")}})
		j, _ := Create(state, dest, m)
		j.WriteChunk(0, raws[0])
		out, err := j.Finalize(tc.policy)
		if err != nil {
			t.Fatal(err)
		}
		if out[0] != tc.path {
			t.Fatalf("%s: placed at %q", tc.policy, out[0])
		}
		old, _ := os.ReadFile(filepath.Join(dest, "b.txt"))
		if (string(old) == "old") != tc.oldKept {
			t.Fatalf("%s: b.txt = %q", tc.policy, old)
		}
	}
}

func TestInterruptAndResume(t *testing.T) {
	state, dest := t.TempDir(), t.TempDir()
	m, raws := build(t, "s2", []src{{"a.bin", randBytes(80000, 2)}})
	j, _ := Create(state, dest, m)
	j.WriteChunk(0, raws[0])
	j.Checkpoint()
	j.WriteChunk(1, raws[1]) // not checkpointed: lost in a crash
	j.Close()
	if _, err := os.Stat(filepath.Join(dest, "a.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("final file after interruption")
	}
	ids, _ := List(state)
	if len(ids) != 1 || ids[0] != "s2" {
		t.Fatalf("not listed as resumable: %v", ids)
	}
	j, err := Open(state, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if !j.Have(0) || j.Have(1) {
		t.Fatal("bitfield wrong after reopen")
	}
	if _, err := j.Finalize(CollisionRename); !errors.Is(err, ErrIncomplete) {
		t.Fatal("finalized incomplete session")
	}
	for _, i := range j.Missing() {
		j.WriteChunk(i, raws[i])
	}
	if _, err := j.Finalize(CollisionRename); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsBadAndCorruptChunks(t *testing.T) {
	state, dest := t.TempDir(), t.TempDir()
	m, raws := build(t, "s3", []src{{"a.bin", randBytes(30000, 3)}})
	j, _ := Create(state, dest, m)
	if err := j.WriteChunk(0, []byte("wrong")); !errors.Is(err, ErrBadChunk) {
		t.Fatal("bad chunk accepted")
	}
	for i := range raws {
		j.WriteChunk(i, raws[i])
	}
	j.Checkpoint()
	f, _ := os.OpenFile(filepath.Join(dest, PartDir, "s3", "a.bin"), os.O_WRONLY, 0)
	f.WriteAt([]byte{0xff, 0xff}, 10)
	f.Close()
	if _, err := j.Finalize(CollisionRename); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("disk corruption not caught: %v", err)
	}
	if j.Have(0) {
		t.Fatal("corrupt chunk should be re-fetched")
	}
}

func TestSymlinkEscapeRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	state, dest, outside := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dest, "docs")); err != nil {
		t.Fatal(err)
	}
	m, raws := build(t, "s4", []src{{"docs/a.txt", []byte("x")}})
	j, _ := Create(state, dest, m)
	j.WriteChunk(0, raws[0])
	if _, err := j.Finalize(CollisionRename); err == nil {
		t.Fatal("finalize followed a symlink out of the destination")
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatal("file written outside destination")
	}
}

func TestUnsafeSessionID(t *testing.T) {
	m, _ := build(t, "../evil", []src{{"a", []byte("x")}})
	if _, err := Create(t.TempDir(), t.TempDir(), m); err == nil {
		t.Fatal("unsafe session id accepted")
	}
}
