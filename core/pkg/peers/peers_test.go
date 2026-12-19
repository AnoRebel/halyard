package peers

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"testing"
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
