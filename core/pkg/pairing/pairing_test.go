package pairing

import (
	"crypto/rand"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

func newID(t *testing.T) identity.Identity {
	seed := make([]byte, 32)
	if _, err := rand.Read(seed); err != nil {
		t.Fatal(err)
	}
	return identity.FromSeed(seed)
}

type outcome struct {
	res Result
	err error
}

// pipe runs both sides concurrently over an in-memory connection.
func pipe(a func(net.Conn) (Result, error), b func(net.Conn) (Result, error)) (outcome, outcome) {
	ca, cb := net.Pipe()
	ch := make(chan outcome, 1)
	go func() {
		r, err := b(cb)
		cb.Close()
		ch <- outcome{r, err}
	}()
	r, err := a(ca)
	ca.Close()
	return outcome{r, err}, <-ch
}

func TestCodePairing(t *testing.T) {
	alice, bob := newID(t), newID(t)
	offer, err := NewOffer(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(offer.Code) != 9 || offer.Code[4] != '-' {
		t.Fatalf("code format %q", offer.Code)
	}
	typed := strings.ReplaceAll(offer.Code, "-", " ")
	a, b := pipe(
		func(c net.Conn) (Result, error) { return JoinWithCode(c, alice, typed) },
		func(c net.Conn) (Result, error) { return AcceptWithCode(c, bob, offer) },
	)
	if a.err != nil || b.err != nil {
		t.Fatalf("join=%v accept=%v", a.err, b.err)
	}
	if a.res.PeerID != bob.ID() || b.res.PeerID != alice.ID() {
		t.Fatal("peers recorded wrong identities")
	}
	if string(a.res.Key) != string(b.res.Key) {
		t.Fatal("keys differ")
	}
}

func TestWrongCodeAndReuse(t *testing.T) {
	alice, bob := newID(t), newID(t)
	offer, _ := NewOffer(time.Minute)
	wrong := "0000-0000"
	if NormalizeCode(offer.Code) == "00000000" {
		wrong = "1111-1111"
	}
	a, b := pipe(
		func(c net.Conn) (Result, error) { return JoinWithCode(c, alice, wrong) },
		func(c net.Conn) (Result, error) { return AcceptWithCode(c, bob, offer) },
	)
	if !errors.Is(a.err, ErrWrongCode) || b.err == nil {
		t.Fatalf("wrong code: join=%v accept=%v", a.err, b.err)
	}
	// The failed attempt consumed the code: even the right code is refused.
	a, b = pipe(
		func(c net.Conn) (Result, error) { return JoinWithCode(c, alice, offer.Code) },
		func(c net.Conn) (Result, error) { return AcceptWithCode(c, bob, offer) },
	)
	if !errors.Is(b.err, ErrUsed) || a.err == nil {
		t.Fatalf("reuse: join=%v accept=%v", a.err, b.err)
	}
}

func TestExpiredCode(t *testing.T) {
	alice, bob := newID(t), newID(t)
	offer, _ := NewOffer(-time.Second)
	a, b := pipe(
		func(c net.Conn) (Result, error) { return JoinWithCode(c, alice, offer.Code) },
		func(c net.Conn) (Result, error) { return AcceptWithCode(c, bob, offer) },
	)
	if !errors.Is(b.err, ErrExpired) || a.err == nil {
		t.Fatalf("join=%v accept=%v", a.err, b.err)
	}
}

func TestTicketPairing(t *testing.T) {
	issuer, joiner := newID(t), newID(t)
	o, err := NewTicket(issuer, []string{"192.0.2.1:4433"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	tk, err := ParseTicket(o.Ticket.Encode())
	if err != nil {
		t.Fatal(err)
	}
	a, b := pipe(
		func(c net.Conn) (Result, error) { return JoinWithTicket(c, joiner, tk) },
		func(c net.Conn) (Result, error) { return AcceptTicket(c, issuer, o) },
	)
	if a.err != nil || b.err != nil {
		t.Fatalf("join=%v accept=%v", a.err, b.err)
	}
	if a.res.PeerID != issuer.ID() || b.res.PeerID != joiner.ID() {
		t.Fatal("wrong identities")
	}
	// Reuse is refused.
	a, b = pipe(
		func(c net.Conn) (Result, error) { return JoinWithTicket(c, joiner, tk) },
		func(c net.Conn) (Result, error) { return AcceptTicket(c, issuer, o) },
	)
	if !errors.Is(b.err, ErrUsed) || a.err == nil {
		t.Fatalf("reuse: join=%v accept=%v", a.err, b.err)
	}
}

func TestTicketWrongIssuer(t *testing.T) {
	issuer, impostor, joiner := newID(t), newID(t), newID(t)
	o, _ := NewTicket(issuer, nil, time.Minute)
	// The impostor answers with a ticket offer holding the same token.
	fake := &TicketOffer{Ticket: o.Ticket, ot: oneTime{expires: time.Now().Add(time.Minute)}}
	a, _ := pipe(
		func(c net.Conn) (Result, error) { return JoinWithTicket(c, joiner, o.Ticket) },
		func(c net.Conn) (Result, error) { return AcceptTicket(c, impostor, fake) },
	)
	if !errors.Is(a.err, ErrIdentityMismatch) {
		t.Fatalf("got %v", a.err)
	}
}

func TestTicketExpiredAndMalformed(t *testing.T) {
	issuer, joiner := newID(t), newID(t)
	o, _ := NewTicket(issuer, nil, -time.Second)
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	if _, err := JoinWithTicket(c1, joiner, o.Ticket); !errors.Is(err, ErrExpired) {
		t.Fatalf("got %v", err)
	}
	for _, s := range []string{"", "halyard1:!!", "other:abc"} {
		if _, err := ParseTicket(s); err == nil {
			t.Fatalf("parsed %q", s)
		}
	}
}
