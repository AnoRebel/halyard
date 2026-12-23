package hub

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/server/internal/config"
)

// relayPair connects two new devices through a relay of e.
func relayPair(t *testing.T, ctx context.Context, e *env) (ca, cb net.Conn, a, b *rendezvous.Client) {
	t.Helper()
	a, b = dial(t, ctx, e.url, newID(), ""), dial(t, ctx, e.url, newID(), "")
	ca, cb = relayBetween(t, ctx, a, b)
	return
}

func relayBetween(t *testing.T, ctx context.Context, a, b *rendezvous.Client) (ca, cb net.Conn) {
	t.Helper()
	ln, _ := rendezvous.RelayTransport{Client: b}.Listen(ctx, "")
	defer ln.Close() // one listener per client at a time
	accepted := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); accepted <- c }()
	ca, err := rendezvous.RelayTransport{Client: a}.Dial(ctx, b.DeviceID())
	if err != nil {
		t.Fatal(err)
	}
	cb = <-accepted
	t.Cleanup(func() { ca.Close(); cb.Close() })
	return ca, cb
}

// pump writes n random bytes into w and reads r until it fails; it returns
// how much arrived and the read error.
func pump(w, r net.Conn, n int) (int64, error) {
	data := make([]byte, n)
	rand.Read(data)
	go writeAll(w, data)
	got, err := io.Copy(io.Discard, io.LimitReader(r, int64(n)))
	if err == nil && got == int64(n) {
		return got, nil
	}
	if err == nil {
		err = io.ErrUnexpectedEOF
	}
	return got, err
}

func quotaCfg(q config.Quota) config.Config {
	cfg := config.Defaults(config.SelfHost)
	cfg.Quota = q
	return cfg
}

func wantQuota(t *testing.T, err error, words string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "quota_exceeded") || !strings.Contains(err.Error(), words) {
		t.Fatalf("want a quota_exceeded error about %q, got %v", words, err)
	}
}

func TestQuotaSessionBytes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{SessionBytes: 256 << 10}))
	ca, cb, a, b := relayPair(t, ctx, e)
	got, err := pump(ca, cb, 1<<20)
	wantQuota(t, err, "per-session limit")
	if got > 256<<10 {
		t.Fatalf("%d bytes passed a 256 KiB limit", got)
	}
	// The sender learns why too, not just that the relay ended: a bare EOF
	// looks like a dropped network and makes it retry.
	_, err = ca.Read(make([]byte, 1))
	wantQuota(t, err, "per-session limit")
	if !errors.Is(err, rendezvous.ErrClosedByServer) {
		t.Fatalf("not recognisable as final: %v", err)
	}
	// The limit is per relay: a new one works.
	ca2, cb2 := relayBetween(t, ctx, a, b)
	if _, err := pump(ca2, cb2, 128<<10); err != nil {
		t.Fatal(err)
	}
}

// The daily limit counts per device and per IP: another device on the same
// address is refused too.
func TestQuotaDayBytes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{DayBytes: 256 << 10}))
	ca, cb, a, b := relayPair(t, ctx, e)
	_, err := pump(ca, cb, 1<<20)
	wantQuota(t, err, "daily relay limit")
	if _, err := a.OpenRelay(ctx, "s", b.DeviceID(), "e2e"); code(err) != proto.CodeQuota {
		t.Fatalf("same device: %v", err)
	}
	c := dial(t, ctx, e.url, newID(), "")
	if _, err := c.OpenRelay(ctx, "s", b.DeviceID(), "e2e"); code(err) != proto.CodeQuota {
		t.Fatalf("same IP, new device: %v", err)
	}
}

func TestQuotaConcurrentRelays(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{ConcurrentRelays: 1}))
	ida := newID()
	a, b := dial(t, ctx, e.url, ida, ""), dial(t, ctx, e.url, newID(), "")
	if _, err := a.OpenRelay(ctx, "s1", b.DeviceID(), "e2e"); err != nil {
		t.Fatal(err)
	}
	_, err := a.OpenRelay(ctx, "s2", b.DeviceID(), "e2e")
	if code(err) != proto.CodeQuota || !strings.Contains(err.Error(), "at most 1") {
		t.Fatalf("second relay: %v", err)
	}
	// Reconnecting doesn't reset the count.
	a = dial(t, ctx, e.url, ida, "")
	if _, err := a.OpenRelay(ctx, "s3", b.DeviceID(), "e2e"); code(err) != proto.CodeQuota {
		t.Fatalf("after a reconnect: %v", err)
	}
}

func TestQuotaRelayTTL(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{RelayTTL: config.Duration(time.Hour)}))
	ca, cb, _, _ := relayPair(t, ctx, e)
	if _, err := pump(ca, cb, 64<<10); err != nil {
		t.Fatal(err)
	}
	e.hub.mu.Lock()
	e.hub.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	e.hub.mu.Unlock()
	e.hub.Expire()
	_, err := cb.Read(make([]byte, 1))
	wantQuota(t, err, "time limit")
}

func TestQuotaRequestRate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{RequestsPerMinute: 10}))
	a := dial(t, ctx, e.url, newID(), "")
	ok, limited := 0, 0
	for range 20 {
		_, err := a.Lookup(ctx, a.DeviceID())
		switch code(err) {
		case "":
			ok++
		case proto.CodeRateLimited:
			limited++
		default:
			t.Fatal(err)
		}
	}
	if ok == 0 || limited == 0 || ok > 10 {
		t.Fatalf("%d allowed, %d limited", ok, limited)
	}
}

func TestQuotaBandwidth(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{Bandwidth: 1 << 20}))
	ca, cb, _, _ := relayPair(t, ctx, e)
	begin := time.Now()
	if _, err := pump(ca, cb, 3<<20); err != nil { // 1 MiB burst, then 2 MiB at 1 MiB/s
		t.Fatal(err)
	}
	if d := time.Since(begin); d < 1500*time.Millisecond {
		t.Fatalf("3 MiB at 1 MiB/s took only %v", d)
	}
}

// Self-host defaults put no limit on a large relayed transfer.
func TestSelfHostUnlimited(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	ca, cb, _, _ := relayPair(t, ctx, e)
	if _, err := pump(ca, cb, 32<<20); err != nil {
		t.Fatal(err)
	}
}

// Opening HTTP relays counts against the request rate like any other request.
func TestHTTPRelayOpenRateLimited(t *testing.T) {
	e := start(t, quotaCfg(config.Quota{RequestsPerMinute: 5}))
	base := strings.Replace(e.url, "ws://", "http://", 1)
	base = strings.TrimSuffix(base, "/v1/ws")
	limited := 0
	for range 12 {
		resp, err := http.Post(base+"/v1/http/relay", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited < 6 {
		t.Fatalf("only %d of 12 relay openings limited at 5 a minute", limited)
	}
}
