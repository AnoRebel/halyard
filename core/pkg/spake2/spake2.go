// Package spake2 implements SPAKE2 (RFC 9382) over edwards25519 with
// SHA-256, HKDF-SHA256 and HMAC-SHA256.
//
// Halyard-specific choices, which other implementations (browser, mobile)
// must match; see testdata/vectors.json:
//
//   - w = SHA-512("halyard/spake2/v1/w" || password) reduced mod p
//     (64 bytes, i.e. more than 64 bits above p, as RFC 9382 §3.2 suggests).
//     No memory-hard function: codes are one-time and nothing password-
//     equivalent is stored, so only online guessing is possible.
//   - In TT, w is encoded big-endian padded to 32 bytes (RFC 9382 §3.3);
//     points use the RFC 8032 compressed encoding.
//   - A and B are the parties' identities (Halyard puts device public keys
//     there, binding them to the shared key).
//   - AAD is empty.
package spake2

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"errors"

	"filippo.io/edwards25519"
)

// M and N from RFC 9382 §6 (edwards25519).
var (
	M = mustPoint("d048032c6ea0b6d697ddc2e86bda85a33adac920f1bf18e1b0c6d166a5cecdaf")
	N = mustPoint("d3bfb518f44f3430f29d0c92af503865a1ed3281dc69b35dd868ba85f886c4ab")
)

func mustPoint(h string) *edwards25519.Point {
	b, err := hex.DecodeString(h)
	if err != nil {
		panic(err)
	}
	p, err := new(edwards25519.Point).SetBytes(b)
	if err != nil {
		panic(err)
	}
	return p
}

// Role says which side of the protocol a party plays.
type Role int

const (
	RoleA Role = iota // uses M
	RoleB             // uses N
)

// ErrBadPeerMessage is returned for invalid or small-order peer elements.
var ErrBadPeerMessage = errors.New("spake2: invalid peer message")

// ErrConfirmation is returned when the peer's confirmation MAC does not match
// (wrong password or tampering).
var ErrConfirmation = errors.New("spake2: key confirmation failed")

// State is one party's in-progress exchange.
type State struct {
	role Role
	w, x *edwards25519.Scalar
	msg  []byte
}

// Password derives w from a password.
func Password(pw []byte) *edwards25519.Scalar {
	h := sha512.New()
	h.Write([]byte("halyard/spake2/v1/w"))
	h.Write(pw)
	w, err := edwards25519.NewScalar().SetUniformBytes(h.Sum(nil))
	if err != nil {
		panic(err)
	}
	return w
}

// Start begins an exchange and returns the state; Message is sent to the peer.
func Start(role Role, pw []byte) (*State, error) {
	var seed [64]byte
	if _, err := rand.Read(seed[:]); err != nil {
		return nil, err
	}
	x, _ := edwards25519.NewScalar().SetUniformBytes(seed[:])
	return start(role, Password(pw), x), nil
}

func start(role Role, w, x *edwards25519.Scalar) *State {
	blind := M
	if role == RoleB {
		blind = N
	}
	// pA = w*M + x*P (or pB = w*N + y*P)
	p := new(edwards25519.Point).ScalarBaseMult(x)
	p.Add(p, new(edwards25519.Point).ScalarMult(w, blind))
	return &State{role: role, w: w, x: x, msg: p.Bytes()}
}

// Message is this party's public element, to send to the peer.
func (s *State) Message() []byte { return s.msg }

// Keys is the outcome of a successful Finish.
type Keys struct {
	Ke      []byte // shared secret (16 bytes)
	confirm []byte // our MAC, to send
	expect  []byte // peer MAC we expect
}

// Confirmation returns the MAC to send to the peer.
func (k *Keys) Confirmation() []byte { return k.confirm }

// Verify checks the peer's confirmation MAC in constant time.
func (k *Keys) Verify(mac []byte) error {
	if !hmac.Equal(mac, k.expect) {
		return ErrConfirmation
	}
	return nil
}

// Finish processes the peer's message. idA and idB are the identities of
// party A and party B (the same on both sides). Ke must not be used until
// Verify succeeds.
func (s *State) Finish(peer, idA, idB []byte) (*Keys, error) {
	pp, err := new(edwards25519.Point).SetBytes(peer)
	if err != nil {
		return nil, ErrBadPeerMessage
	}
	unblind := N
	if s.role == RoleB {
		unblind = M
	}
	// K = h*x*(peer - w*unblind)
	t := new(edwards25519.Point).Subtract(pp, new(edwards25519.Point).ScalarMult(s.w, unblind))
	t.MultByCofactor(t)
	k := new(edwards25519.Point).ScalarMult(s.x, t)
	if k.Equal(edwards25519.NewIdentityPoint()) == 1 {
		return nil, ErrBadPeerMessage
	}
	pA, pB := s.msg, peer
	if s.role == RoleB {
		pA, pB = peer, s.msg
	}
	tt := transcript(idA, idB, pA, pB, k.Bytes(), wBytes(s.w))
	sum := sha256.Sum256(tt)
	ke, ka := sum[:16], sum[16:]
	kc, err := hkdf.Key(sha256.New, ka, nil, "ConfirmationKeys", 32)
	if err != nil {
		return nil, err
	}
	cA, cB := mac(kc[:16], tt), mac(kc[16:], tt)
	out := &Keys{Ke: append([]byte(nil), ke...), confirm: cA, expect: cB}
	if s.role == RoleB {
		out.confirm, out.expect = cB, cA
	}
	return out, nil
}

func mac(key, msg []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(msg)
	return m.Sum(nil)
}

// wBytes encodes w big-endian (the library's encoding is little-endian).
func wBytes(w *edwards25519.Scalar) []byte {
	le := w.Bytes()
	be := make([]byte, len(le))
	for i := range le {
		be[i] = le[len(le)-1-i]
	}
	return be
}

func transcript(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = binary.LittleEndian.AppendUint64(out, uint64(len(p)))
		out = append(out, p...)
	}
	return out
}
