package grants

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGrants(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "shared")
	os.Mkdir(root, 0o755)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir) // so "shared" exists relative to the working folder
	s := Open(dir)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	for _, bad := range []string{"shared", "./shared", filepath.Join(dir, "missing"), filepath.Join(dir, "grants.json")} {
		if bad == filepath.Join(dir, "grants.json") {
			os.WriteFile(bad, []byte("[]"), 0o600)
		}
		if _, err := s.Add(Grant{Peer: "p1", Root: bad}); err == nil {
			t.Errorf("Add(%q) accepted", bad)
		}
	}
	if _, err := s.Add(Grant{Root: root}); err == nil {
		t.Error("grant without a device accepted")
	}

	g, err := s.Add(Grant{Peer: "p1", Root: link + "/./"})
	if err != nil {
		t.Fatal(err)
	}
	canon, _ := filepath.EvalSymlinks(root)
	if g.Root != canon {
		t.Errorf("root %q, want canonical %q", g.Root, canon)
	}
	exp := now.Add(time.Hour)
	rw, _ := s.Add(Grant{Peer: "p1", Root: root, Write: true, Expires: &exp})

	// Reopen: everything persisted.
	s2 := Open(dir)
	s2.now = s.now
	if gs, _ := s2.List(); len(gs) != 2 {
		t.Fatalf("listed %d grants, want 2", len(gs))
	}
	if gs, _ := s2.For("p1"); len(gs) != 2 {
		t.Errorf("For(p1) = %d", len(gs))
	}
	if _, err := s2.Check("p1", g.ID, false); err != nil {
		t.Error(err)
	}
	if _, err := s2.Check("p1", g.ID, true); !errors.Is(err, ErrDenied) {
		t.Errorf("write on read-only grant: %v", err)
	}
	if _, err := s2.Check("p2", g.ID, false); !errors.Is(err, ErrDenied) {
		t.Errorf("other device: %v", err)
	}
	if _, err := s2.Check("p1", "nope", false); !errors.Is(err, ErrDenied) {
		t.Errorf("unknown grant: %v", err)
	}
	if _, err := s2.Check("p1", rw.ID, true); err != nil {
		t.Error(err)
	}

	now = now.Add(2 * time.Hour) // past rw's expiry
	if _, err := s2.Check("p1", rw.ID, false); !errors.Is(err, ErrExpired) {
		t.Errorf("expired: %v", err)
	}
	if gs, _ := s2.Get(rw.ID); gs.State(now) != "expired" {
		t.Errorf("state %q", gs.State(now))
	}
	if gs, _ := s2.For("p1"); len(gs) != 1 {
		t.Errorf("For after expiry = %d", len(gs))
	}

	if _, err := s2.Revoke(g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Check("p1", g.ID, false); !errors.Is(err, ErrRevoked) {
		t.Errorf("revoked (other handle): %v", err)
	}
	if _, err := s.Edit(g.ID, true, nil); !errors.Is(err, ErrRevoked) {
		t.Errorf("edit revoked: %v", err)
	}

	c, err := s.Add(Grant{Code: true, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if c.State(now) != "pending" {
		t.Errorf("code state %q", c.State(now))
	}
	if _, err := s.Check("", c.ID, false); !errors.Is(err, ErrDenied) {
		t.Errorf("unredeemed code grant: %v", err)
	}
	if _, err := s.Bind(c.ID, "p3"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Bind(c.ID, "p4"); err == nil {
		t.Error("rebinding a redeemed code grant")
	}
	if _, err := s.Check("p3", c.ID, false); err != nil {
		t.Error(err)
	}
	if err := s.Remove(c.ID); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "grants.json")); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
}
