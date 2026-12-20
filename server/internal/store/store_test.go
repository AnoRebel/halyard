package store

import (
	"context"
	"sync"
	"testing"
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
