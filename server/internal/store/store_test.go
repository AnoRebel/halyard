package store

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestReopenKeepsState(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var mode string
	s.db.QueryRow("PRAGMA journal_mode").Scan(&mode)
	if mode != "wal" {
		t.Fatalf("journal mode %q", mode)
	}
	s.SetSetting(ctx, "instance", "x")
	s.AddBan(ctx, "dev1", "spam")
	s.AddUsage(ctx, "2026-12-20", "device:dev1", 10)
	s.Close()

	s, err = Open(dir) // migrations do not run twice
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, ok, _ := s.Setting(ctx, "instance"); !ok || v != "x" {
		t.Fatal("setting lost")
	}
	if b, _ := s.Banned(ctx, "dev1"); !b {
		t.Fatal("ban lost")
	}
	if n, _ := s.Usage(ctx, "2026-12-20", "device:dev1"); n != 10 {
		t.Fatal("usage lost", n)
	}
	bans, _ := s.Bans(ctx)
	if len(bans) != 1 || bans[0].Reason != "spam" {
		t.Fatalf("%+v", bans)
	}
	if ok, _ := s.RemoveBan(ctx, "dev1"); !ok {
		t.Fatal("unban")
	}
	if b, _ := s.Banned(ctx, "dev1"); b {
		t.Fatal("still banned")
	}
	s.db.Exec("PRAGMA user_version = 99")
	s.Close()
	if _, err := Open(dir); err == nil {
		t.Fatal("opened a newer schema")
	}
}

// Many writers on two connections (two Stores on one file, as with two
// processes) lose no increments.
func TestConcurrentUsage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var wg sync.WaitGroup
	for i := range 40 {
		st := a
		if i%2 == 1 {
			st = b
		}
		wg.Go(func() {
			for range 25 {
				if _, err := st.AddUsage(ctx, "d", "ip:1", 1); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if n, _ := a.Usage(ctx, "d", "ip:1"); n != 1000 {
		t.Fatalf("usage %d, want 1000", n)
	}
	a.PruneUsage(ctx, "e")
	if n, _ := b.Usage(ctx, "d", "ip:1"); n != 0 {
		t.Fatal("not pruned")
	}
}

func TestDrops(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC().Truncate(time.Second)
	for _, d := range []Drop{
		{ID: "a", Sender: "s", Recipient: "bob", Size: 10, TokenHash: []byte{1}, Expires: now.Add(time.Hour)},
		{ID: "b", Sender: "s", Recipient: "bob", Size: 5, TokenHash: []byte{2}, Expires: now.Add(-time.Minute)},
		{ID: "c", Sender: "s", Size: 7, TokenHash: []byte{3}, Expires: now.Add(time.Hour)},
	} {
		if err := s.CreateDrop(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := s.DropBytes(ctx); n != 22 {
		t.Fatal("reserved", n)
	}
	if l, _ := s.DropsFor(ctx, "bob"); len(l) != 0 {
		t.Fatal("incomplete drop listed")
	}
	s.SetReceived(ctx, "a", 10)
	if l, _ := s.DropsFor(ctx, "bob"); len(l) != 1 || l[0].ID != "a" || !l[0].Complete() || !l[0].Expires.Equal(now.Add(time.Hour)) {
		t.Fatalf("%+v", l)
	}
	if l, _ := s.ExpiredDrops(ctx, now); len(l) != 1 || l[0].ID != "b" {
		t.Fatalf("expired %+v", l)
	}
	s.DeleteDrop(ctx, "b")
	if _, ok, _ := s.GetDrop(ctx, "b"); ok {
		t.Fatal("not deleted")
	}
	if d, ok, _ := s.GetDrop(ctx, "c"); !ok || d.Recipient != "" || d.Size != 7 {
		t.Fatalf("%+v", d)
	}
}
