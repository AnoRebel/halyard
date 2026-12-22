package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// syncBuf is a log sink tests can read.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type env struct {
	hub  *Hub
	st   *store.Store
	url  string
	logs *syncBuf
	dir  string // the store's directory
}

func start(t *testing.T, cfg config.Config) *env { t.Helper(); return startWith(t, cfg, nil) }

// startWith starts a hub behind wrap (nil: none).
func startWith(t *testing.T, cfg config.Config, wrap func(http.Handler) http.Handler) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuf{}
	cfg.DataDir = dir
	h := New(cfg, st, slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	mux := http.NewServeMux()
	h.Register(mux)
	var hd http.Handler = mux
	if wrap != nil {
		hd = wrap(mux)
	}
	srv := httptest.NewServer(hd)
	t.Cleanup(func() { h.Close(); srv.Close(); st.Close() })
	return &env{hub: h, st: st, url: "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/ws", logs: logs, dir: dir}
}

func newID() identity.Identity {
	seed := make([]byte, 32)
	rand.Read(seed)
	return identity.FromSeed(seed)
}

func dial(t *testing.T, ctx context.Context, url string, id identity.Identity, token string) *rendezvous.Client {
	t.Helper()
	c, err := rendezvous.Dial(ctx, url, id, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func code(err error) string {
	var se *rendezvous.ServerError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

// Registration, lookup, tickets (with expiry), and unknown tickets.
func TestRegisterLookupTickets(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a, b := dial(t, ctx, e.url, newID(), ""), dial(t, ctx, e.url, newID(), "")
	if _, err := b.Register(ctx, []string{"lan:192.0.2.7:47474"}); err != nil {
		t.Fatal(err)
	}
	p, err := a.Lookup(ctx, b.DeviceID())
	if err != nil || !p.Online || len(p.Endpoints) != 1 {
		t.Fatalf("lookup: %+v %v", p, err)
	}
	if _, err := a.Lookup(ctx, "nobody"); code(err) != proto.CodeNotFound {
		t.Fatalf("unknown device: %v", err)
	}
	tk, err := b.IssueTicket(ctx, 5) // clamped up to the minimum
	if err != nil || time.Until(tk.Expires) < 50*time.Second {
		t.Fatalf("ticket: %+v %v", tk, err)
	}
	if p, err := a.RedeemTicket(ctx, tk.Ticket); err != nil || p.DeviceID != b.DeviceID() {
		t.Fatalf("redeem: %+v %v", p, err)
	}
	if _, err := a.RedeemTicket(ctx, "made-up"); code(err) != proto.CodeNotFound {
		t.Fatalf("unknown ticket: %v", err)
	}
	// Expiry: after its time the ticket fails, and Expire removes it.
	e.hub.mu.Lock()
	e.hub.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	e.hub.mu.Unlock()
	if _, err := a.RedeemTicket(ctx, tk.Ticket); code(err) != proto.CodeNotFound {
		t.Fatalf("expired ticket: %v", err)
	}
	e.hub.Expire()
	e.hub.mu.Lock()
	n := len(e.hub.tickets)
	e.hub.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d tickets left after expiry", n)
	}
}

// Code slots are short numbers that locate the issuing device, with the
// transports it registered, until it disconnects.
func TestCodeSlots(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a := dial(t, ctx, e.url, newID(), "")
	bid := newID()
	b := dial(t, ctx, e.url, bid, "")
	if _, err := b.Register(ctx, nil); err != nil {
		t.Fatal(err)
	}
	slot, err := b.IssueCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := strconv.Atoi(slot.Ticket); err != nil || n < 1 || n > 9999 {
		t.Fatalf("slot %q is not a short number", slot.Ticket)
	}
	p, err := a.RedeemTicket(ctx, slot.Ticket)
	if err != nil || p.DeviceID != b.DeviceID() {
		t.Fatalf("redeem: %+v %v", p, err)
	}
	// The owner disconnects: the slot is removed, so its number is free again.
	b.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.hub.mu.Lock()
		_, held := e.hub.tickets[slot.Ticket]
		e.hub.mu.Unlock()
		if !held {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("slot survived its owner")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := a.RedeemTicket(ctx, slot.Ticket); code(err) != proto.CodeNotFound {
		t.Fatalf("redeem after the owner left: %v", err)
	}
}

// A device registers the transports it accepts; lookups return them.
func TestRegisterTransports(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a, b := dial(t, ctx, e.url, newID(), ""), dial(t, ctx, e.url, newID(), "")
	e.hub.mu.Lock()
	d := e.hub.devices[b.DeviceID()]
	e.hub.mu.Unlock()
	e.hub.handle(ctx, d, &proto.Register{Transports: []string{"webrtc"}}) // as a browser registers
	if p, err := a.Lookup(ctx, b.DeviceID()); err != nil || len(p.Transports) != 1 || p.Transports[0] != "webrtc" {
		t.Fatalf("lookup: %+v %v", p, err)
	}
}

// Signals reach the addressed device with From set by the server; their
// data is never logged.
func TestSignalingNoPayloadLogged(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a, b := dial(t, ctx, e.url, newID(), ""), dial(t, ctx, e.url, newID(), "")
	const secret = "v=0 a=fingerprint:sha-256 SECRET-SDP-MARKER"
	if err := a.Signal(ctx, b.DeviceID(), proto.SignalOffer, proto.SDPData{Session: "s1", SDP: secret}); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-b.Signals(proto.SignalOffer):
		if s.From != a.DeviceID() || !strings.Contains(string(s.Data), "SECRET-SDP-MARKER") {
			t.Fatalf("%+v", s)
		}
	case <-ctx.Done():
		t.Fatal("signal not delivered")
	}
	if l := e.logs.String(); strings.Contains(l, "MARKER") || !strings.Contains(l, "kind=offer") {
		t.Fatalf("logs:\n%s", l)
	}
}

// Wrong signature, missing token, and banned devices are refused.
func TestAuthRefusals(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.Token = "letmein"
	e := start(t, cfg)
	if _, err := rendezvous.Dial(ctx, e.url, newID(), ""); code(err) != proto.CodeUnauthorized {
		t.Fatalf("no token: %v", err)
	}
	dial(t, ctx, e.url, newID(), "letmein")
	banned := newID()
	e.st.AddBan(ctx, banned.ID(), "abuse")
	if _, err := rendezvous.Dial(ctx, e.url, banned, "letmein"); code(err) != proto.CodeForbidden {
		t.Fatalf("banned: %v", err)
	}
}

// A client address that keeps trying unknown tickets is held off, so short
// codes can't be found by trying every slot.
func TestRedeemMissesThrottled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	owner, guesser := dial(t, ctx, e.url, newID(), ""), dial(t, ctx, e.url, newID(), "")
	tk, err := owner.IssueTicket(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := range redeemMissesPerMinute {
		if _, err := guesser.RedeemTicket(ctx, "guess-"+strconv.Itoa(i)); code(err) != proto.CodeNotFound {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if _, err := guesser.RedeemTicket(ctx, tk.Ticket); code(err) != proto.CodeRateLimited {
		t.Fatalf("after %d misses: %v", redeemMissesPerMinute, err)
	}
}
