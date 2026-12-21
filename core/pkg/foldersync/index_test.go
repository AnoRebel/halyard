package foldersync

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
)

var small = chunk.Params{Polynomial: chunk.DefaultPolynomial, Min: 1 << 10, Avg: 4 << 10, Max: 16 << 10}

func write(t *testing.T, root, rel, data string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPairsAndIndex(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	s := Open(state)
	for _, bad := range []Pair{
		{Peer: "p", Root: "rel"},
		{Root: root},
		{Peer: "p", Root: root, Policy: "coin-flip"},
		{Peer: "p", Root: root, ID: "Bad ID"},
		{Peer: "p", Root: root, Exclude: []string{"["}},
	} {
		if _, err := s.Add(bad); err == nil {
			t.Errorf("Add(%+v) accepted", bad)
		}
	}
	p, err := s.Add(Pair{Peer: "p", Root: root, Exclude: []string{"*.tmp", "node_modules"}, Chunking: small, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Policy != KeepBoth || p.ID == "" {
		t.Fatalf("defaults: %+v", p)
	}
	if _, err := s.Add(Pair{Peer: "q", Root: filepath.Join(root)}); err == nil {
		t.Error("overlapping pair accepted")
	}
	if _, err := s.Add(Pair{Peer: "q", Root: t.TempDir(), ID: p.ID}); err == nil {
		t.Error("duplicate ID accepted")
	}
	if got, _ := Open(state).Get(p.ID); got.Chunking != small || got.Exclude[1] != "node_modules" {
		t.Fatalf("reopened pair: %+v", got)
	}
	if !Compatible(PreferLocal, PreferRemote) || Compatible(PreferLocal, PreferLocal) || !Compatible(KeepBoth, KeepBoth) || Compatible(Newest, KeepBoth) {
		t.Error("Compatible")
	}

	write(t, root, "a.txt", "alpha")
	write(t, root, "docs/b.txt", "bravo")
	write(t, root, "x.tmp", "skip me")
	write(t, root, "node_modules/m.js", "skip me")
	write(t, root, ".halyard-z.part", "skip me")
	os.Symlink("a.txt", filepath.Join(root, "link"))
	now := time.Unix(1000, 0)
	ix, err := Scan(p, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for k := range ix {
		paths = append(paths, k)
	}
	want := map[string]bool{"a.txt": true, "docs": true, "docs/b.txt": true}
	if len(ix) != len(want) {
		t.Fatalf("indexed %v", paths)
	}
	for k := range want {
		if _, ok := ix[k]; !ok {
			t.Fatalf("missing %s in %v", k, paths)
		}
	}
	if err := s.SaveIndex(p.ID, ix); err != nil {
		t.Fatal(err)
	}
	re, _ := Open(state).LoadIndex(p.ID)
	if !reflect.DeepEqual(re, ix) {
		t.Fatal("index changed on reopen")
	}

	// Agree on everything, then change things.
	base := Base{}
	for k, e := range ix {
		base[k] = e.State()
	}
	s.SaveBase(p.ID, base)
	base, _ = s.LoadBase(p.ID)
	if c := Changes(ix, base); len(c) != 0 {
		t.Fatalf("changes right after agreeing: %v", c)
	}
	write(t, root, "a.txt", "alpha, edited")
	os.Remove(filepath.Join(root, "docs", "b.txt"))
	write(t, root, "c.txt", "charlie")
	ix2, _ := Scan(p, re, now.Add(time.Minute))
	c := Changes(ix2, base)
	if len(c) != 3 || c["docs/b.txt"] != "" || c["c.txt"] == "" || c["a.txt"] == base["a.txt"] {
		t.Fatalf("changes %v", c)
	}
	if tb := ix2["docs/b.txt"]; !tb.Deleted || tb.DeletedAt != now.Add(time.Minute).UnixNano() {
		t.Fatalf("tombstone %+v", tb)
	}
	// An unchanged file isn't read again: its chunks come from the old index.
	fake := re["docs/b.txt"]
	fake.Path, fake.Size, fake.MTime = "a.txt", ix2["a.txt"].Size, ix2["a.txt"].MTime
	re["a.txt"] = fake
	if ix3, _ := Scan(p, re, now); ix3["a.txt"].ID != fake.ID {
		t.Fatal("size+mtime fast path not taken")
	}
	// Once both agree the file is gone, the tombstone goes.
	base["docs/b.txt"] = ""
	ix2.Prune(base)
	if _, ok := ix2["docs/b.txt"]; ok {
		t.Fatal("agreed tombstone kept")
	}
	if err := s.Remove(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Dir(p.ID)); !os.IsNotExist(err) {
		t.Fatal("pair state left after Remove")
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); err != nil {
		t.Fatal("Remove touched the folder")
	}
}
