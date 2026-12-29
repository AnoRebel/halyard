package peers

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	k1, _, _ := ed25519.GenerateKey(nil)
	k2, _, _ := ed25519.GenerateKey(nil)
	s.Put(Peer{ID: "abcd1111", Name: "laptop", Key: k1})
	s.Put(Peer{ID: "abcd2222", Key: k2})
	if p, err := s.Find("laptop"); err != nil || p.ID != "abcd1111" {
		t.Fatal(p, err)
	}
	if p, err := s.Find("ABCD-2"); err != nil || p.ID != "abcd2222" {
		t.Fatal(p, err)
	}
	if _, err := s.Find("abcd"); err == nil {
		t.Fatal("ambiguous prefix accepted")
	}
	if _, err := s.Find("zzz"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	s.Put(Peer{ID: "abcd1111", Key: k1, Addrs: []string{"127.0.0.1:1"}}) // update keeps name
	if p, _ := s.Find("laptop"); len(p.Addrs) != 1 {
		t.Fatal("update lost")
	}
	if _, ok := s.ByKey(k2); !ok {
		t.Fatal("ByKey")
	}
	s.Remove("laptop")
	if ps, _ := s.List(); len(ps) != 1 {
		t.Fatal("remove")
	}
	if fi, _ := os.Stat(filepath.Join(dir, "peers.json")); fi.Mode().Perm() != 0o600 {
		t.Fatal("mode", fi.Mode())
	}
}

// Trusted peers are found by name/ID and key but never saved or listed.
func TestTrust(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	key := make(ed25519.PublicKey, ed25519.PublicKeySize)
	key[0] = 7
	s.Trust(Peer{ID: "abcdef", Key: key})
	if p, err := s.Find("abc"); err != nil || p.ID != "abcdef" {
		t.Fatalf("find: %+v %v", p, err)
	}
	if _, ok := s.ByKey(key); !ok {
		t.Fatal("by key")
	}
	if ps, _ := s.List(); len(ps) != 0 {
		t.Fatalf("listed: %+v", ps)
	}
	if _, ok := Open(dir).ByKey(key); ok {
		t.Fatal("trust was saved")
	}
}

func TestContacts(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	pub, _, _ := ed25519.GenerateKey(nil)
	if err := s.Remember(Peer{ID: "abc123", Name: "shared-abc1", Key: pub}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	s.Remember(Peer{ID: "old999", Name: "gone", Key: pub}, time.Now().Add(-time.Second))
	s = Open(dir) // another process
	if p, err := s.Find("shared-abc1"); err != nil || p.ID != "abc123" {
		t.Fatalf("Find contact: %v %v", p, err)
	}
	if _, err := s.Find("gone"); err == nil {
		t.Fatal("expired contact found")
	}
	if ps, _ := s.List(); len(ps) != 0 {
		t.Fatal("contact listed as paired")
	}
	if _, ok := s.ByKey(pub); ok {
		t.Fatal("contact trusted for incoming connections")
	}
}

// TestTrustPaired: a one-shot code used with a device that is paired already
// leaves one device to find, the saved one with its name.
func TestTrustPaired(t *testing.T) {
	s := Open(t.TempDir())
	key, _, _ := ed25519.GenerateKey(nil)
	s.Put(Peer{ID: "abcd1111", Name: "laptop", Key: key})
	s.Trust(Peer{ID: "abcd1111", Key: key})
	if got, err := s.Find("abcd1111"); err != nil || got.Name != "laptop" {
		t.Fatalf("Find = %+v, %v; want the paired laptop", got, err)
	}
}
