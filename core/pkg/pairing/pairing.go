// Package pairing pairs two devices so each records the other's verified
// ed25519 public key, either with a one-time short code (SPAKE2) or with a
// ticket (QR/link) carrying the issuer's key and endpoint hints.
//
// Both protocols run over any reliable byte stream; messages are
// newline-delimited JSON objects with a "v" version field.
package pairing

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/spake2"
)

const version = 1

const maxLine = 4096

var (
	ErrExpired          = errors.New("pairing: code or ticket expired")
	ErrUsed             = errors.New("pairing: code or ticket already used")
	ErrWrongCode        = errors.New("pairing: wrong code")
	ErrIdentityMismatch = errors.New("pairing: peer identity does not match")
	ErrBadSignature     = errors.New("pairing: invalid peer signature")
	ErrProtocol         = errors.New("pairing: protocol error")
)

// Result is a successful pairing.
type Result struct {
	PeerKey ed25519.PublicKey
	PeerID  string
	// Key is a shared secret from the code exchange (nil for tickets).
	Key []byte
}

// oneTime enforces single use and expiry.
type oneTime struct {
	mu      sync.Mutex
	expires time.Time
	used    bool
}

func (o *oneTime) consume(now time.Time) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.used {
		return ErrUsed
	}
	o.used = true // a failed attempt also burns it: one guess per code
	if now.After(o.expires) {
		return ErrExpired
	}
	return nil
}

// Offer is a one-time short code shown on the device being paired with.
type Offer struct {
	Code string
	ot   oneTime
}

// NewOffer creates a random code "NNNN-NNNN" valid for ttl.
func NewOffer(ttl time.Duration) (*Offer, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100_000_000))
	if err != nil {
		return nil, err
	}
	s := fmt.Sprintf("%08d", n.Int64())
	return &Offer{Code: s[:4] + "-" + s[4:], ot: oneTime{expires: time.Now().Add(ttl)}}, nil
}

// NormalizeCode keeps only digits, so "1234 5678" and "1234-5678" match.
func NormalizeCode(code string) string {
	var b strings.Builder
	for _, r := range code {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type msg struct {
	V       int    `json:"v"`
	Pub     []byte `json:"pub,omitempty"`
	Spake   []byte `json:"spake,omitempty"`
	Confirm []byte `json:"confirm,omitempty"`
	Sig     []byte `json:"sig,omitempty"`
	Token   []byte `json:"token,omitempty"`
	Nonce   []byte `json:"nonce,omitempty"`
	Error   string `json:"error,omitempty"`
}

type wire struct {
	rw  io.ReadWriter
	enc *json.Encoder
}

func newWire(rw io.ReadWriter) *wire { return &wire{rw, json.NewEncoder(rw)} }

func (w *wire) send(m msg) error { m.V = version; return w.enc.Encode(m) }

func (w *wire) fail(err error) error { _ = w.send(msg{Error: err.Error()}); return err }

// recv reads exactly one line (byte by byte, no read-ahead), so whatever
// the peer sends after the exchange (a session handshake) stays unread.
func (w *wire) recv() (msg, error) {
	var m msg
	var line []byte
	for b := make([]byte, 1); ; {
		n, err := w.rw.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			if line = append(line, b[0]); len(line) > maxLine {
				return m, fmt.Errorf("%w: message too long", ErrProtocol)
			}
		}
		if err != nil {
			return m, err
		}
	}
	if err := json.Unmarshal(line, &m); err != nil {
		return m, fmt.Errorf("%w: %v", ErrProtocol, err)
	}
	if m.V != version {
		return m, fmt.Errorf("%w: unsupported version %d", ErrProtocol, m.V)
	}
	if m.Error != "" {
		return m, fmt.Errorf("pairing: peer reported: %s", m.Error)
	}
	return m, nil
}

func pubKey(b []byte) (ed25519.PublicKey, error) {
	if len(b) != ed25519.PublicKeySize {
		return nil, ErrProtocol
	}
	return ed25519.PublicKey(b), nil
}

func codeSigned(role string, pA, pB, pubA, pubB []byte) []byte {
	return join([]byte("halyard/pair/code/v1/"+role), pA, pB, pubA, pubB)
}

func join(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, byte(len(p)>>8), byte(len(p)))
		out = append(out, p...)
	}
	return out
}

// JoinWithCode runs on the device where the user typed the code (party A).
func JoinWithCode(rw io.ReadWriter, self identity.Identity, code string) (Result, error) {
	w := newWire(rw)
	st, err := spake2.Start(spake2.RoleA, []byte(NormalizeCode(code)))
	if err != nil {
		return Result{}, err
	}
	pubA := self.Public()
	if err := w.send(msg{Pub: pubA, Spake: st.Message()}); err != nil {
		return Result{}, err
	}
	m, err := w.recv()
	if err != nil {
		return Result{}, err
	}
	pubB, err := pubKey(m.Pub)
	if err != nil {
		return Result{}, w.fail(err)
	}
	keys, err := st.Finish(m.Spake, pubA, pubB)
	if err != nil {
		return Result{}, w.fail(err)
	}
	if keys.Verify(m.Confirm) != nil {
		return Result{}, w.fail(ErrWrongCode)
	}
	if !ed25519.Verify(pubB, codeSigned("B", st.Message(), m.Spake, pubA, pubB), m.Sig) {
		return Result{}, w.fail(ErrBadSignature)
	}
	sig := self.Sign(codeSigned("A", st.Message(), m.Spake, pubA, pubB))
	if err := w.send(msg{Confirm: keys.Confirmation(), Sig: sig}); err != nil {
		return Result{}, err
	}
	return Result{PeerKey: pubB, PeerID: identity.IDOf(pubB), Key: keys.Ke}, nil
}

// AcceptWithCode runs on the device that showed the code (party B). The offer
// is consumed by the first attempt, right or wrong.
func AcceptWithCode(rw io.ReadWriter, self identity.Identity, o *Offer) (Result, error) {
	w := newWire(rw)
	m, err := w.recv()
	if err != nil {
		return Result{}, err
	}
	if err := o.ot.consume(time.Now()); err != nil {
		return Result{}, w.fail(err)
	}
	pubA, err := pubKey(m.Pub)
	if err != nil {
		return Result{}, w.fail(err)
	}
	st, err := spake2.Start(spake2.RoleB, []byte(NormalizeCode(o.Code)))
	if err != nil {
		return Result{}, err
	}
	pubB := self.Public()
	keys, err := st.Finish(m.Spake, pubA, pubB)
	if err != nil {
		return Result{}, w.fail(err)
	}
	sig := self.Sign(codeSigned("B", m.Spake, st.Message(), pubA, pubB))
	if err := w.send(msg{Pub: pubB, Spake: st.Message(), Confirm: keys.Confirmation(), Sig: sig}); err != nil {
		return Result{}, err
	}
	m2, err := w.recv()
	if err != nil {
		return Result{}, err
	}
	if keys.Verify(m2.Confirm) != nil {
		return Result{}, w.fail(ErrWrongCode)
	}
	if !ed25519.Verify(pubA, codeSigned("A", m.Spake, st.Message(), pubA, pubB), m2.Sig) {
		return Result{}, w.fail(ErrBadSignature)
	}
	return Result{PeerKey: pubA, PeerID: identity.IDOf(pubA), Key: keys.Ke}, nil
}
