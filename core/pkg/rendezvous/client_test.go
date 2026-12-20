package rendezvous

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

func newID(t *testing.T) identity.Identity {
	seed := make([]byte, 32)
	rand.Read(seed)
	return identity.FromSeed(seed)
}

func dial(t *testing.T, ctx context.Context, url string, id identity.Identity, token string) *Client {
	t.Helper()
	c, err := Dial(ctx, url, id, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestClientAgainstStub(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv := rvstub.New(rvstub.Options{Token: "letmein", STUN: "127.0.0.1:3478"})
	defer srv.Close()
	ida, idb := newID(t), newID(t)

	// Authentication.
	if _, err := Dial(ctx, srv.URL(), ida, ""); err == nil {
		t.Fatal("connected without the instance token")
	}
	var se *ServerError
	if _, err := Dial(ctx, srv.URL(), ida, "wrong"); !errors.As(err, &se) || se.Code != proto.CodeUnauthorized {
		t.Fatalf("wrong token: %v", err)
	}
	a := dial(t, ctx, srv.URL(), ida, "letmein")
	b := dial(t, ctx, srv.URL(), idb, "letmein")
	if a.DeviceID() != ida.ID() || a.STUN() != "127.0.0.1:3478" {
		t.Fatalf("welcome: %s %s", a.DeviceID(), a.STUN())
	}

	// Register and look up.
	if _, err := b.Register(ctx, []string{"quic:203.0.113.5:47474"}); err != nil {
		t.Fatal(err)
	}
	p, err := a.Lookup(ctx, idb.ID())
	if err != nil || !p.Online || len(p.Endpoints) != 1 || p.Endpoints[0] != "quic:203.0.113.5:47474" ||
		identity.IDOf(p.Key) != idb.ID() {
		t.Fatalf("lookup: %+v %v", p, err)
	}
	if _, err := a.Lookup(ctx, "nobody"); !errors.As(err, &se) || se.Code != proto.CodeNotFound {
		t.Fatalf("lookup unknown: %v", err)
	}

	// Tickets.
	tk, err := b.IssueTicket(ctx, 0)
	if err != nil || tk.Ticket == "" || !tk.Expires.After(time.Now()) {
		t.Fatalf("ticket: %+v %v", tk, err)
	}
	if p, err := a.RedeemTicket(ctx, tk.Ticket); err != nil || p.DeviceID != idb.ID() {
		t.Fatalf("redeem: %+v %v", p, err)
	}
	if _, err := a.RedeemTicket(ctx, "forged"); err == nil {
		t.Fatal("forged ticket redeemed")
	}

	// Signaling: the server stamps the real sender.
	if err := a.Signal(ctx, idb.ID(), proto.SignalPunch, proto.PunchData{Session: "s1", Addrs: []string{"198.51.100.7:40000"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-b.Signals(proto.SignalPunch):
		var pd proto.PunchData
		if s.From != ida.ID() || s.Kind != proto.SignalPunch || json.Unmarshal(s.Data, &pd) != nil || pd.Session != "s1" {
			t.Fatalf("signal: %+v", s)
		}
	case <-ctx.Done():
		t.Fatal("no signal")
	}

	// Relay allocation reaches both sides; non-e2e is refused locally.
	r, err := a.OpenRelay(ctx, "s1", idb.ID(), secure.ModeE2E)
	if err != nil || r.URL == "" || r.Token == "" {
		t.Fatalf("relay: %+v %v", r, err)
	}
	select {
	case rb := <-b.Relays():
		if rb.Session != "s1" || rb.Token == "" || rb.Token == r.Token {
			t.Fatalf("peer relay: %+v", rb)
		}
	case <-ctx.Done():
		t.Fatal("peer got no relay_ready")
	}
	if _, err := a.OpenRelay(ctx, "s2", idb.ID(), secure.ModeTransport); err == nil {
		t.Fatal("relay opened for a transport-mode session")
	}

	// After the server goes away, requests fail instead of hanging.
	srv.Close()
	<-a.Done()
	if _, err := a.Lookup(ctx, idb.ID()); !errors.Is(err, ErrClosed) {
		t.Fatalf("after close: %v", err)
	}
}
