package journal

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func write(t *testing.T, j *Journal, raws [][]byte, chunks []int) {
	t.Helper()
	for _, i := range chunks {
		if err := j.WriteChunk(i, raws[i]); err != nil {
			t.Fatal(err)
		}
	}
}

// Some files are taken, the program restarts, and the rest comes later.
func TestChooseFiles(t *testing.T) {
	state, dest := t.TempDir(), t.TempDir()
	src := files() // docs/, docs/a.bin, empty.txt, b.txt
	m, raws := build(t, "s1", src)
	j, err := Create(state, dest, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Choose([]int{99}, nil); err == nil {
		t.Fatal("chose a file the transfer doesn't have")
	}
	if err := j.Choose([]int{3, 0, 3}, nil); err != nil { // a folder doesn't count
		t.Fatal(err)
	}
	if got := j.Chosen(); !slices.Equal(got, []int{3}) {
		t.Fatalf("chosen %v", got)
	}
	if w := j.Wanted(); w != 5 {
		t.Fatalf("wanted %d bytes, want 5", w)
	}
	// Data of a file left out, such as from before the choice was narrowed.
	write(t, j, raws, []int{m.Files[1].FirstChunk})
	if err := j.Checkpoint(); err != nil {
		t.Fatal(err)
	}
	j.Close()

	if j, err = Open(state, "s1"); err != nil {
		t.Fatal(err)
	}
	if miss := j.Missing(); !slices.Equal(miss, []int{m.Files[3].FirstChunk}) {
		t.Fatalf("after a restart it asks for %v", miss)
	}
	write(t, j, raws, j.Missing())
	paths, err := j.Finalize(CollisionRename)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(paths, []string{"", "", "", "b.txt"}) {
		t.Fatalf("paths %q", paths)
	}
	j.Close()
	ents, _ := os.ReadDir(dest)
	if len(ents) != 1 || ents[0].Name() != "b.txt" {
		t.Fatalf("the destination holds %v, want only b.txt", ents)
	}
	s, err := Load(state, "s1")
	if err != nil || !s.Partial || !slices.Equal(s.Left, []int{1, 2}) || s.Bytes != 5 || s.Dest != dest {
		t.Fatalf("%+v, %v", s, err)
	}

	if j, err = Open(state, "s1"); err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if err := j.Choose([]int{1, 2}, nil); err != nil {
		t.Fatal(err)
	}
	if s, _ := Load(state, "s1"); s.Partial {
		t.Fatal("still partial while more files are wanted")
	}
	if slices.Contains(j.Missing(), m.Files[3].FirstChunk) {
		t.Fatal("asks again for a file that is saved")
	}
	if _, err := j.ReadChunk(m.Files[3].FirstChunk); err == nil {
		t.Fatal("read a chunk of a file that was moved away")
	}
	write(t, j, raws, j.Missing())
	if paths, err = j.Finalize(CollisionRename); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(paths, []string{"docs", "docs/a.bin", "empty.txt", ""}) {
		t.Fatalf("paths %q", paths)
	}
	for _, f := range src {
		if f.data == nil {
			continue
		}
		if got, _ := os.ReadFile(filepath.Join(dest, f.path)); !bytes.Equal(got, f.data) {
			t.Fatalf("%s differs", f.path)
		}
	}
	if _, err := Load(state, "s1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the journal of a whole transfer is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, PartDir)); !os.IsNotExist(err) {
		t.Fatal("partial data is still there")
	}
}

// Partial data deleted from outside is fetched again.
func TestLostPartialData(t *testing.T) {
	state, dest := t.TempDir(), t.TempDir()
	m, raws := build(t, "s1", files())
	j, err := Create(state, dest, m)
	if err != nil {
		t.Fatal(err)
	}
	write(t, j, raws, j.Missing())
	j.Checkpoint()
	j.Close()
	os.Remove(filepath.Join(dest, PartDir, "s1", "docs", "a.bin"))
	if j, err = Open(state, "s1"); err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if _, err := j.Finalize(CollisionRename); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("got %v, want ErrIncomplete", err)
	}
	if n := len(j.Missing()); n != m.Files[1].ChunkCount {
		t.Fatalf("asks for %d chunks, want the file's %d", n, m.Files[1].ChunkCount)
	}
}
