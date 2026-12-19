package secure

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

// ErrAuth is returned when the peer's identity or signature does not verify.
var ErrAuth = errors.New("session authentication failed")

const hsVersion = 1

// Peer is the authenticated result of a handshake.
type Peer struct {
	Key ed25519.PublicKey
	ID  string
	// PairKey is the 32-byte pairwise key for this session. It is derived only
	// from ephemeral X25519 secrets (identity keys only sign), so it has
	// forward secrecy.
	PairKey []byte
}

type hsMsg struct {
	V       int    `json:"v"`
	Session []byte `json:"sid,omitempty"`
	Pub     []byte `json:"pub,omitempty"`
	Eph     []byte `json:"eph,omitempty"`
	Sig     []byte `json:"sig,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ChannelBinder is implemented by connections whose transport has its own
// TLS (QUIC): ChannelBinding returns a TLS exporter value both ends share.
// The handshake signs it, so a machine in the middle that terminates the
// TLS cannot pass the device handshake through (which would expose
// transport-mode sessions, protected only by that TLS).
type ChannelBinder interface {
	ChannelBinding() ([]byte, error)
}

func channelBinding(rw io.ReadWriter) ([]byte, error) {
	if b, ok := rw.(ChannelBinder); ok {
		return b.ChannelBinding()
	}
	return nil, nil
}

func hsTranscript(role string, sid, pubI, ephI, pubR, ephR, cb []byte) []byte {
	out := []byte("halyard/session/v1/" + role)
	for _, p := range [][]byte{sid, pubI, ephI, pubR, ephR, cb} {
		out = append(out, byte(len(p)>>8), byte(len(p)))
		out = append(out, p...)
	}
	return out
}

func derive(shared, sid, transcript []byte) ([]byte, error) {
	th := sha256.Sum256(transcript)
	return hkdf.Key(sha256.New, shared, sid, "halyard/session/v1/pair-key|"+string(th[:]), 32)
}

// Initiate runs the initiator side of the handshake for session sid. If
// expect is non-nil, the responder must present exactly that identity key
// (from pairing or a ticket); otherwise any key is accepted and returned.
func Initiate(rw io.ReadWriter, self identity.Identity, sid []byte, expect ed25519.PublicKey) (Peer, error) {
	enc, dec := hsCodec{rw}, hsCodec{rw}
	cb, err := channelBinding(rw)
	if err != nil {
		return Peer{}, err
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return Peer{}, err
	}
	pubI, ephI := []byte(self.Public()), eph.PublicKey().Bytes()
	if err := enc.Encode(hsMsg{V: hsVersion, Session: sid, Pub: pubI, Eph: ephI}); err != nil {
		return Peer{}, err
	}
	var m hsMsg
	if err := readHS(dec, &m); err != nil {
		return Peer{}, err
	}
	fail := func(err error) (Peer, error) {
		_ = enc.Encode(hsMsg{V: hsVersion, Error: "authentication failed"})
		return Peer{}, err
	}
	if len(m.Pub) != ed25519.PublicKeySize || (expect != nil && !expect.Equal(ed25519.PublicKey(m.Pub))) {
		return fail(ErrAuth)
	}
	tR := hsTranscript("R", sid, pubI, ephI, m.Pub, m.Eph, cb)
	if !ed25519.Verify(m.Pub, tR, m.Sig) {
		return fail(ErrAuth)
	}
	peerEph, err := ecdh.X25519().NewPublicKey(m.Eph)
	if err != nil {
		return fail(ErrAuth)
	}
	shared, err := eph.ECDH(peerEph)
	if err != nil {
		return fail(ErrAuth)
	}
	tI := hsTranscript("I", sid, pubI, ephI, m.Pub, m.Eph, cb)
	if err := enc.Encode(hsMsg{V: hsVersion, Sig: self.Sign(tI)}); err != nil {
		return Peer{}, err
	}
	k, err := derive(shared, sid, tI)
	if err != nil {
		return Peer{}, err
	}
	return Peer{Key: ed25519.PublicKey(m.Pub), ID: identity.IDOf(m.Pub), PairKey: k}, nil
}

// Respond runs the responder side. allow decides whether an initiator key is
// acceptable for the session (e.g., a paired device or a listed recipient);
// nil accepts any key.
func Respond(rw io.ReadWriter, self identity.Identity, allow func(sid []byte, key ed25519.PublicKey) bool) (sid []byte, p Peer, err error) {
	enc, dec := hsCodec{rw}, hsCodec{rw}
	cb, err := channelBinding(rw)
	if err != nil {
		return nil, Peer{}, err
	}
	var m hsMsg
	if err := readHS(dec, &m); err != nil {
		return nil, Peer{}, err
	}
	fail := func(err error) ([]byte, Peer, error) {
		_ = enc.Encode(hsMsg{V: hsVersion, Error: "authentication failed"})
		return nil, Peer{}, err
	}
	if len(m.Pub) != ed25519.PublicKeySize || len(m.Session) == 0 {
		return fail(ErrAuth)
	}
	if allow != nil && !allow(m.Session, ed25519.PublicKey(m.Pub)) {
		return fail(ErrAuth)
	}
	peerEph, err := ecdh.X25519().NewPublicKey(m.Eph)
	if err != nil {
		return fail(ErrAuth)
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, Peer{}, err
	}
	shared, err := eph.ECDH(peerEph)
	if err != nil {
		return fail(ErrAuth)
	}
	pubR, ephR := []byte(self.Public()), eph.PublicKey().Bytes()
	tR := hsTranscript("R", m.Session, m.Pub, m.Eph, pubR, ephR, cb)
	if err := enc.Encode(hsMsg{V: hsVersion, Pub: pubR, Eph: ephR, Sig: self.Sign(tR)}); err != nil {
		return nil, Peer{}, err
	}
	var m2 hsMsg
	if err := readHS(dec, &m2); err != nil {
		return nil, Peer{}, err
	}
	tI := hsTranscript("I", m.Session, m.Pub, m.Eph, pubR, ephR, cb)
	if !ed25519.Verify(m.Pub, tI, m2.Sig) {
		return fail(ErrAuth)
	}
	k, err := derive(shared, m.Session, tI)
	if err != nil {
		return nil, Peer{}, err
	}
	return m.Session, Peer{Key: ed25519.PublicKey(m.Pub), ID: identity.IDOf(m.Pub), PairKey: k}, nil
}

// hsCodec frames handshake messages as length (4 bytes, big-endian) || JSON
// and reads exactly one message at a time, so the handshake never consumes
// bytes that belong to whatever the peer sends next.
type hsCodec struct{ rw io.ReadWriter }

const maxHS = 4096

func (c hsCodec) Encode(m hsMsg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeFull(c.rw, binary.BigEndian.AppendUint32(nil, uint32(len(b))), b)
}

func writeFull(w io.Writer, parts ...[]byte) error {
	for _, p := range parts {
		if _, err := w.Write(p); err != nil {
			return err
		}
	}
	return nil
}

func (c hsCodec) Decode(m *hsMsg) error {
	var h [4]byte
	if _, err := io.ReadFull(c.rw, h[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(h[:])
	if n > maxHS {
		return fmt.Errorf("%w: handshake message too large", ErrAuth)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(c.rw, b); err != nil {
		return err
	}
	return json.Unmarshal(b, m)
}

func readHS(dec hsCodec, m *hsMsg) error {
	if err := dec.Decode(m); err != nil {
		return err
	}
	if m.V != hsVersion {
		return fmt.Errorf("handshake: unsupported version %d", m.V)
	}
	if m.Error != "" {
		return fmt.Errorf("%w: peer reported %s", ErrAuth, m.Error)
	}
	return nil
}
