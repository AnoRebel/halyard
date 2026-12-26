package foldersync

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

func has(t *testing.T, s *side, rel string, want bool) {
	t.Helper()
	_, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(rel)))
	if (err == nil) != want {
		t.Errorf("%s: exists %v, want %v", rel, err == nil, want)
	}
}

// bothWays syncs three times from each side: nothing may drift.
func bothWays(t *testing.T, a, b *side) {
	t.Helper()
	for range 3 {
		syncOnce(t, a, b, Options{})
		syncOnce(t, b, a, Options{})
	}
}

// TestOneSideLeavesOut: what one device leaves out, by any kind of filter,
// is never moved, and above all never deleted, on either device.
func TestOneSideLeavesOut(t *testing.T) {
	filters := map[string]func(*Pair){
		"exclude":      func(p *Pair) { p.Exclude = []string{"Videos"} },
		"exclude deep": func(p *Pair) { p.Exclude = []string{"Videos/*"} },
		"include":      func(p *Pair) { p.Include = []string{"*.txt"} },
		"skip":         func(p *Pair) { p.Skip = []string{"Videos"} },
	}
	for name, f := range filters {
		t.Run(name+" from the start", func(t *testing.T) {
			a, b := newSides(t, "", "")
			a.s.Update(a.p.ID, f)
			write(t, b.root, "Videos/old/x.mp4", "video")
			write(t, b.root, "a.txt", "a")
			bothWays(t, a, b)
			has(t, a, "a.txt", true)
			has(t, a, "Videos/old/x.mp4", false)
			has(t, b, "Videos/old/x.mp4", true)
		})
		t.Run(name+" later", func(t *testing.T) {
			a, b := newSides(t, "", "")
			write(t, b.root, "Videos/old/x.mp4", "video")
			bothWays(t, a, b)
			has(t, a, "Videos/old/x.mp4", true)
			a.s.Update(a.p.ID, f)
			bothWays(t, a, b)
			has(t, a, "Videos/old/x.mp4", true)
			has(t, b, "Videos/old/x.mp4", true)
			os.RemoveAll(filepath.Join(a.root, "Videos")) // free the space here
			bothWays(t, a, b)
			has(t, b, "Videos/old/x.mp4", true)
		})
	}
}

// TestSkipAndBack: a folder left out, deleted to free space, and synced
// again comes back, even if no sync ran in between.
func TestSkipAndBack(t *testing.T) {
	for _, between := range []bool{true, false} {
		a, b := newSides(t, "", "")
		write(t, a.root, "Videos/x.mp4", "video")
		write(t, a.root, "Photos/1.jpg", "photo")
		bothWays(t, a, b)
		if _, err := a.s.SetSkip(a.p.ID, []string{"Videos"}); err != nil {
			t.Fatal(err)
		}
		os.RemoveAll(filepath.Join(a.root, "Videos"))
		if between {
			bothWays(t, a, b)
			write(t, b.root, "Videos/new.mp4", "new")
			bothWays(t, a, b)
			has(t, a, "Videos", false)
		}
		if _, err := a.s.SetSkip(a.p.ID, nil); err != nil {
			t.Fatal(err)
		}
		bothWays(t, a, b)
		has(t, a, "Videos/x.mp4", true)
		has(t, b, "Videos/x.mp4", true)
		has(t, a, "Videos/new.mp4", between)
		same(t, a, b)
		os.RemoveAll(filepath.Join(a.root, "Videos")) // synced again: a deletion counts again
		bothWays(t, a, b)
		has(t, b, "Videos", false)
	}
}

// TestFolderAroundSkipped: deleting a folder on one device keeps what the
// other left out inside it.
func TestFolderAroundSkipped(t *testing.T) {
	a, b := newSides(t, "", "")
	write(t, a.root, "Trip/Raw/1.raw", "raw")
	write(t, a.root, "Trip/1.jpg", "jpg")
	bothWays(t, a, b)
	a.s.SetSkip(a.p.ID, []string{"Trip/Raw"})
	os.RemoveAll(filepath.Join(b.root, "Trip"))
	bothWays(t, a, b)
	has(t, a, "Trip/Raw/1.raw", true)
	has(t, a, "Trip/1.jpg", false)
	has(t, b, "Trip", false)
}

func TestSetSkipPaths(t *testing.T) {
	a, _ := newSides(t, "", "")
	p, err := a.s.SetSkip(a.p.ID, []string{"b", "a/c", "a-b", "a", "b"})
	if err != nil || !slices.Equal(p.Skip, []string{"a", "a-b", "b"}) {
		t.Fatalf("%v %v", p.Skip, err)
	}
	if !p.Wanted("abc", true) || p.Wanted("a/c/d", false) {
		t.Fatal("skip matches whole names only")
	}
	for _, bad := range []string{"", ".", "..", "../x", "/x", "a/", "a//b"} {
		if _, err := a.s.SetSkip(a.p.ID, []string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// TestOldVersionRefused: a device that doesn't know about filters would
// delete its copy of what this one leaves out.
func TestOldVersionRefused(t *testing.T) {
	_, b := newSides(t, "", "")
	ca, cb := net.Pipe()
	go b.s.Server(b.p).Serve(cb, secure.ModeTransport, nil, []byte("x"))
	c, _ := remotefs.NewClient(ca, secure.ModeTransport, nil, []byte("x"))
	defer c.Close()
	old := map[string]string{"pair": b.p.ID, "policy": KeepBoth}
	if err := c.Call("sync", old, nil); err != nil {
		t.Fatalf("nothing left out: %v", err)
	}
	b.s.SetSkip(b.p.ID, []string{"Videos"})
	if err := c.Call("sync", old, nil); err == nil || !strings.Contains(err.Error(), "update Halyard") {
		t.Fatalf("an old version may sync: %v", err)
	}
}

// TestFolders: what's here, what only the other device has, and what's
// left out, with sizes.
func TestFolders(t *testing.T) {
	a, b := newSides(t, "", "")
	write(t, a.root, "Photos/Raw/1.raw", "12345")
	write(t, a.root, "Photos/1.jpg", "123")
	write(t, b.root, "Videos/x.mp4", "1234567")
	list := func() (out []string) {
		t.Helper()
		l, err := a.s.Folders(a.p.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range l {
			out = append(out, fmt.Sprintf("%s %d %d here=%v skipped=%v", f.Path, f.Files, f.Bytes, f.Here, f.Skipped))
		}
		return out
	}
	syncOnce(t, a, b, Options{DryRun: true})
	want := []string{"Photos 2 8 here=true skipped=false", "Photos/Raw 1 5 here=true skipped=false", "Videos 1 7 here=false skipped=false"}
	if got := list(); !slices.Equal(got, want) {
		t.Fatalf("after a preview: %q", got)
	}
	a.s.SetSkip(a.p.ID, []string{"Videos", "Photos/Raw"})
	bothWays(t, a, b)
	has(t, a, "Videos", false)
	want = []string{"Photos 2 8 here=true skipped=false", "Photos/Raw 1 5 here=true skipped=true", "Videos 1 7 here=false skipped=true"}
	if got := list(); !slices.Equal(got, want) {
		t.Fatalf("left out: %q", got)
	}
	// Deleted here to free up space: the folder around it still counts it.
	write(t, b.root, "Photos/Raw/1.raw", "12345")
	os.RemoveAll(filepath.Join(a.root, "Photos/Raw"))
	bothWays(t, a, b)
	want[1] = "Photos/Raw 1 5 here=false skipped=true"
	if got := list(); !slices.Equal(got, want) {
		t.Fatalf("left out and deleted: %q", got)
	}
}
