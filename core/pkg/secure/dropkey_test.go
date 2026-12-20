package secure

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

func TestSealToDevice(t *testing.T) {
	seed := make([]byte, 32)
	rand.Read(seed)
	bob, eve := identity.FromSeed(seed), identity.FromSeed(make([]byte, 32))
	// The converted public key matches the one derived from the seed.
	priv, _ := selfX25519(bob)
	pub, err := deviceX25519(bob.Public())
	if err != nil || !bytes.Equal(priv.PublicKey().Bytes(), pub.Bytes()) {
		t.Fatal("X25519 conversion mismatch", err)
	}
	sid := []byte("drop-session")
	ck, _ := NewContentKey(sid)
	eph, wrapped, err := ck.SealToDevice(bob.Public())
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenFromDevice(bob, sid, eph, wrapped)
	if err != nil || !bytes.Equal(got.Bytes(), ck.Bytes()) {
		t.Fatal("bob cannot open", err)
	}
	if _, err := OpenFromDevice(eve, sid, eph, wrapped); err == nil {
		t.Fatal("another device opened it")
	}
	if _, err := OpenFromDevice(bob, []byte("other"), eph, wrapped); err == nil {
		t.Fatal("opened under another session")
	}
	// All-zero bytes decode to a low-order point; the exchange must fail.
	if _, _, err := ck.SealToDevice(make([]byte, 32)); err == nil {
		t.Fatal("sealed to a low-order key")
	}
}
