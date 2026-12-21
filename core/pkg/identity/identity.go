// Package identity manages the device's persistent ed25519 identity.
package identity

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"strings"
)

// Identity is a device keypair. Its ID is derived from the public key.
type Identity struct {
	priv ed25519.PrivateKey
}

// FromSeed builds an Identity from a 32-byte ed25519 seed.
func FromSeed(seed []byte) Identity { return Identity{priv: ed25519.NewKeyFromSeed(seed)} }

// Ephemeral returns a new random identity that lives only in memory
// (anonymous sessions).
func Ephemeral() Identity {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return Identity{priv: priv}
}

// Public returns the public key.
func (i Identity) Public() ed25519.PublicKey { return i.priv.Public().(ed25519.PublicKey) }

// Sign signs msg with the device key.
func (i Identity) Sign(msg []byte) []byte { return ed25519.Sign(i.priv, msg) }

// Seed returns the private seed. Callers must never log it.
func (i Identity) Seed() []byte { return i.priv.Seed() }

// ID returns the device ID for this identity.
func (i Identity) ID() string { return IDOf(i.Public()) }

// String returns only the public device ID, so an Identity printed by mistake
// never reveals key material.
func (i Identity) String() string { return i.ID() }

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// IDOf returns the device ID of a public key: lowercase base32 of the first
// 20 bytes of SHA-256(public key), 32 characters.
func IDOf(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return strings.ToLower(b32.EncodeToString(sum[:20]))
}

// Display formats a device ID for people to compare, e.g. "abcd-efgh-...".
func Display(id string) string {
	var parts []string
	for len(id) > 4 {
		parts = append(parts, id[:4])
		id = id[4:]
	}
	return strings.Join(append(parts, id), "-")
}
