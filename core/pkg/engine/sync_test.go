package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/foldersync"
)

func TestFolderSync(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	ra, rb := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(ra, "from-a.txt"), []byte("A"), 0o644)
	os.WriteFile(filepath.Join(rb, "from-b.txt"), []byte("B"), 0o644)
	pa, err := a.Syncs().Add(foldersync.Pair{Peer: b.Identity().ID(), Root: ra, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	// b isn't reachable yet: the run is paused, not failed for good.
	bp, _ := a.peers.Find("b")
	bp.Addrs = []string{"127.0.0.1:1"}
	a.peers.Put(bp)
	if res, err := a.SyncNow(ctx, pa.ID, SyncOptions{}); err == nil || !res.Paused {
		t.Fatalf("unreachable: %+v %v", res, err)
	}
	if p, _ := a.Syncs().Get(pa.ID); p.Last == nil || !p.Last.Paused {
		t.Fatal("last result not kept")
	}

	ln, err := b.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	bp.Addrs = []string{ln.Addr().String()}
	a.peers.Put(bp)
	// b has no pair with that ID: refused, with how to add it.
	if _, err := a.SyncNow(ctx, pa.ID, SyncOptions{}); err == nil {
		t.Fatal("synced without a pair on b")
	}
	// A device that isn't the pair's peer can't use it.
	c := newEngine(t)
	pair(t, c, b)
	b.Syncs().Add(foldersync.Pair{ID: pa.ID, Peer: a.Identity().ID(), Root: rb, Enabled: true})
	cp, _ := c.Syncs().Add(foldersync.Pair{ID: pa.ID, Peer: b.Identity().ID(), Root: t.TempDir(), Enabled: true})
	cb, _ := c.peers.Find("b")
	cb.Addrs = []string{ln.Addr().String()}
	c.peers.Put(cb)
	if _, err := c.SyncNow(ctx, cp.ID, SyncOptions{}); err == nil {
		t.Fatal("another device used the pair")
	}

	// Automatic: both folders end up with both files, and a later change
	// on a reaches b by itself.
	actx, stop := context.WithCancel(ctx)
	defer stop()
	go a.AutoSync(actx, AutoSyncOptions{Watch: foldersync.WatchOptions{Debounce: 100 * time.Millisecond}, Retry: 100 * time.Millisecond, Reload: 200 * time.Millisecond})
	waitFile := func(path, want string) {
		t.Helper()
		for range 100 {
			if got, err := os.ReadFile(path); err == nil && string(got) == want {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("%s never became %q", path, want)
	}
	waitFile(filepath.Join(rb, "from-a.txt"), "A")
	waitFile(filepath.Join(ra, "from-b.txt"), "B")
	for i := 0; ; i++ { // b only answered, and knows it is in sync too
		if p, _ := b.Syncs().Get(pa.ID); p.Last != nil && p.Last.Error == "" {
			break
		} else if i == 100 {
			t.Fatal("the answering device recorded no sync")
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.WriteFile(filepath.Join(ra, "later.txt"), []byte("L"), 0o644)
	waitFile(filepath.Join(rb, "later.txt"), "L")
	// Left out, then synced again: the pair starts over at once, without
	// a change in the folder.
	a.Syncs().SetSkip(pa.ID, []string{"Videos"})
	a.SyncsChanged()
	os.MkdirAll(filepath.Join(rb, "Videos"), 0o755)
	os.WriteFile(filepath.Join(rb, "Videos", "x.mp4"), []byte("V"), 0o644)
	os.WriteFile(filepath.Join(ra, "again.txt"), []byte("G"), 0o644)
	waitFile(filepath.Join(rb, "again.txt"), "G")
	if _, err := os.Stat(filepath.Join(ra, "Videos")); err == nil {
		t.Fatal("a left out folder was synced")
	}
	a.Syncs().SetSkip(pa.ID, nil)
	a.SyncsChanged()
	waitFile(filepath.Join(ra, "Videos", "x.mp4"), "V")
	// Turned off: no more runs.
	a.Syncs().Update(pa.ID, func(p *foldersync.Pair) { p.Enabled = false })
	time.Sleep(500 * time.Millisecond)
	os.WriteFile(filepath.Join(ra, "off.txt"), []byte("O"), 0o644)
	time.Sleep(700 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(rb, "off.txt")); err == nil {
		t.Fatal("synced while turned off")
	}
}
