package pairing

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

const ticketPrefix = "halyard1:"

// Ticket is shared out of band (QR code, link). It names the issuer's
// identity key and where to reach it, plus a one-time token.
type Ticket struct {
	V       int      `json:"v"`
	Key     []byte   `json:"key"`
	Hints   []string `json:"hints,omitempty"`
	Token   []byte   `json:"token"`
	Expires int64    `json:"exp"` // unix seconds
}

// Encode returns the text form "halyard1:<base64url JSON>".
func (t Ticket) Encode() string {
	b, _ := json.Marshal(t)
	return ticketPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// Link returns the ticket as a halyard://pair link.
func (t Ticket) Link() string { return "halyard://pair?t=" + url.QueryEscape(t.Encode()) }

// ParseTicket decodes and sanity-checks a ticket string, or a halyard://pair
// link carrying one.
func ParseTicket(s string) (Ticket, error) {
	s = strings.TrimSpace(s)
	if u, err := url.Parse(s); err == nil && u.Scheme == "halyard" && u.Host == "pair" {
		s = u.Query().Get("t")
	}
	if !strings.HasPrefix(s, ticketPrefix) {
		return Ticket{}, errors.New("pairing: not a Halyard ticket")
	}
	b, err := base64.RawURLEncoding.DecodeString(s[len(ticketPrefix):])
	if err != nil {
		return Ticket{}, errors.New("pairing: malformed ticket")
	}
	var t Ticket
	if err := json.Unmarshal(b, &t); err != nil {
		return Ticket{}, errors.New("pairing: malformed ticket")
	}
	if t.V != version || len(t.Key) != ed25519.PublicKeySize || len(t.Token) != 16 {
		return Ticket{}, errors.New("pairing: unsupported or invalid ticket")
	}
	return t, nil
}

// TicketOffer is the issuer's side of a ticket: single use, with expiry.
type TicketOffer struct {
	Ticket Ticket
	ot     oneTime
}

// NewTicket issues a ticket for self, valid for ttl.
func NewTicket(self identity.Identity, hints []string, ttl time.Duration) (*TicketOffer, error) {
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	exp := time.Now().Add(ttl)
	return &TicketOffer{
		Ticket: Ticket{V: version, Key: self.Public(), Hints: hints, Token: tok, Expires: exp.Unix()},
		ot:     oneTime{expires: exp},
	}, nil
}

func ticketSigned(role string, token, pubI, nonceI, pubR, nonceR []byte) []byte {
	return join([]byte("halyard/pair/ticket/v1/"+role), token, pubI, nonceI, pubR, nonceR)
}

func nonce() ([]byte, error) {
	n := make([]byte, 16)
	_, err := rand.Read(n)
	return n, err
}

// JoinWithTicket runs on the device that received the ticket, over a
// connection it dialed using the ticket's hints.
func JoinWithTicket(rw io.ReadWriter, self identity.Identity, t Ticket) (Result, error) {
	if time.Now().Unix() > t.Expires {
		return Result{}, ErrExpired
	}
	w := newWire(rw)
	nI, err := nonce()
	if err != nil {
		return Result{}, err
	}
	pubI := self.Public()
	if err := w.send(msg{Token: t.Token, Pub: pubI, Nonce: nI}); err != nil {
		return Result{}, err
	}
	m, err := w.recv()
	if err != nil {
		return Result{}, err
	}
	if !ed25519.PublicKey(t.Key).Equal(ed25519.PublicKey(m.Pub)) {
		return Result{}, w.fail(ErrIdentityMismatch)
	}
	if !ed25519.Verify(t.Key, ticketSigned("R", t.Token, pubI, nI, m.Pub, m.Nonce), m.Sig) {
		return Result{}, w.fail(ErrBadSignature)
	}
	sig := self.Sign(ticketSigned("I", t.Token, pubI, nI, m.Pub, m.Nonce))
	if err := w.send(msg{Sig: sig}); err != nil {
		return Result{}, err
	}
	return Result{PeerKey: ed25519.PublicKey(t.Key), PeerID: identity.IDOf(t.Key)}, nil
}

// AcceptTicket runs on the issuer. The ticket is consumed by the first
// connection that presents its token.
func AcceptTicket(rw io.ReadWriter, self identity.Identity, o *TicketOffer) (Result, error) {
	w := newWire(rw)
	m, err := w.recv()
	if err != nil {
		return Result{}, err
	}
	if subtle.ConstantTimeCompare(m.Token, o.Ticket.Token) != 1 {
		return Result{}, w.fail(errors.New("pairing: unknown ticket"))
	}
	if err := o.ot.consume(time.Now()); err != nil {
		return Result{}, w.fail(err)
	}
	pubI, err := pubKey(m.Pub)
	if err != nil {
		return Result{}, w.fail(err)
	}
	nR, err := nonce()
	if err != nil {
		return Result{}, err
	}
	pubR := self.Public()
	sig := self.Sign(ticketSigned("R", o.Ticket.Token, pubI, m.Nonce, pubR, nR))
	if err := w.send(msg{Pub: pubR, Nonce: nR, Sig: sig}); err != nil {
		return Result{}, err
	}
	m2, err := w.recv()
	if err != nil {
		return Result{}, err
	}
	if !ed25519.Verify(pubI, ticketSigned("I", o.Ticket.Token, pubI, m.Nonce, pubR, nR), m2.Sig) {
		return Result{}, w.fail(ErrBadSignature)
	}
	return Result{PeerKey: pubI, PeerID: identity.IDOf(pubI)}, nil
}
