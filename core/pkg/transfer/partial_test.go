package transfer

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
)

// index returns the manifest index of payload/name.
func (f *fixture) index(t *testing.T, name string) int {
	t.Helper()
	i := slices.IndexFunc(f.m.Files, func(e manifest.File) bool { return e.Path == "payload/"+name })
	if i < 0 {
		t.Fatalf("no %s in the manifest", name)
	}
	return i
}

func TestReceiveOnlySomeFiles(t *testing.T) {
	f := newFixture(t, "e2e", 1, Options{}, payload)
	notes, big, empty := f.index(t, "text/notes.txt"), f.index(t, "big.bin"), f.index(t, "text/empty.txt")
	state, dest := t.TempDir(), t.TempDir()
	r := receiver(t, state, dest)
	r.KeepRest = true
	r.Choose = func(*manifest.Manifest, Inside) (Choice, bool) { return Choice{Files: []int{notes}}, true }
	res, rerr, serr := f.run(t, r, f.recipients[0], 0)
	if rerr != nil || !errors.Is(serr, ErrPartial) || res.Complete || !slices.Equal(res.Left, sorted(big, empty)) {
		t.Fatalf("%+v: %v, %v", res, rerr, serr)
	}
	if got := f.sentChunks.Load(); got != int64(f.m.Files[notes].ChunkCount) {
		t.Fatalf("sent %d chunks, want only the file's %d", got, f.m.Files[notes].ChunkCount)
	}
	sameTree(t, map[string][]byte{"text/notes.txt": payload["text/notes.txt"]}, dest)
	if _, err := os.Stat(filepath.Join(dest, "payload", "big.bin")); !os.IsNotExist(err) {
		t.Fatal("a file that was left out was saved")
	}

	// The sender comes back by itself: nothing more is wanted.
	f.sentChunks.Store(0)
	r = receiver(t, state, dest)
	r.KeepRest = true
	if _, rerr, serr = f.run(t, r, f.recipients[0], 0); rerr != nil || !errors.Is(serr, ErrPartial) || f.sentChunks.Load() != 0 {
		t.Fatalf("again: %v, %v, %d chunks", rerr, serr, f.sentChunks.Load())
	}

	// The rest goes to the same folder, even if another one is set by now,
	// and what arrived isn't sent again.
	r = receiver(t, state, t.TempDir())
	r.Choose = func(*manifest.Manifest, Inside) (Choice, bool) { return Choice{Files: []int{big, empty}}, true }
	res, rerr, serr = f.run(t, r, f.recipients[0], 0)
	if rerr != nil || serr != nil || !res.Complete {
		t.Fatal(rerr, serr)
	}
	if got := f.sentChunks.Load(); got != int64(f.m.Files[big].ChunkCount) {
		t.Fatalf("sent %d chunks for the rest, want %d", got, f.m.Files[big].ChunkCount)
	}
	sameTree(t, payload, dest)
}

// An interrupted transfer goes on with the files chosen before.
func TestChoiceSurvivesInterruption(t *testing.T) {
	f := newFixture(t, "e2e", 1, Options{}, payload)
	big := f.index(t, "big.bin")
	state, dest := t.TempDir(), t.TempDir()
	r := receiver(t, state, dest)
	r.CheckpointEvery = 1
	r.Choose = func(*manifest.Manifest, Inside) (Choice, bool) { return Choice{Files: []int{big}}, true }
	if _, err, _ := f.run(t, r, f.recipients[0], 60_000); err == nil {
		t.Fatal("expected the cut connection to fail")
	}
	res, rerr, serr := f.run(t, receiver(t, state, dest), f.recipients[0], 0)
	if rerr != nil || !errors.Is(serr, ErrPartial) || len(res.Left) != 2 {
		t.Fatalf("%+v: %v, %v", res, rerr, serr)
	}
	sameTree(t, map[string][]byte{"big.bin": payload["big.bin"]}, dest)
	if _, err := journal.Load(state, f.m.SessionID); err == nil {
		t.Fatal("kept a transfer whose rest can't be asked for")
	}
}

func sorted(v ...int) []int { slices.Sort(v); return v }
