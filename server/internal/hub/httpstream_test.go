package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/server/internal/config"
)

// lossy loses every nth answered POST and every nth GET that carried frames,
// after the server acted on them, as a dropped connection would.
type lossy struct {
	every             int64
	posts, gets       atomic.Int64
	lostPost, lostGet atomic.Int64
}

func (l *lossy) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil || !strings.HasPrefix(req.URL.Path, "/v1/http/s/") {
		return resp, err
	}
	var lose bool
	switch {
	case req.Method == http.MethodPost:
		lose = l.posts.Add(1)%l.every == 0
		if lose {
			l.lostPost.Add(1)
		}
	case req.Method == http.MethodGet && resp.StatusCode == http.StatusOK:
		lose = l.gets.Add(1)%l.every == 0
		if lose {
			l.lostGet.Add(1)
		}
	}
	if lose {
		resp.Body.Close()
		return nil, errors.New("lossy: response lost")
	}
	return resp, nil
}

func (l *lossy) check(t *testing.T) {
	t.Helper()
	if l.lostPost.Load() == 0 || l.lostGet.Load() == 0 {
		t.Fatalf("lost %d POST and %d GET answers; the test proves nothing", l.lostPost.Load(), l.lostGet.Load())
	}
}

// writeAll writes b in small pieces, so it takes many requests.
func writeAll(c net.Conn, b []byte) error {
	for len(b) > 0 {
		k := min(len(b), 32<<10)
		if _, err := c.Write(b[:k]); err != nil {
			return err
		}
		b = b[k:]
	}
	return nil
}

func httpURL(wsURL string) string { return "http" + strings.TrimPrefix(wsURL, "ws") }

// blockWS refuses WebSocket upgrades, as some proxies do.
func blockWS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "websockets blocked", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// An HTTP-only device whose responses get lost does everything a WebSocket
// device does, with a WebSocket device on the other end.
func TestHTTPOnlyControl(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	l := &lossy{every: 3}
	a, err := rendezvous.DialWith(ctx, httpURL(e.url), newID(), "", rendezvous.Options{HTTPClient: &http.Client{Transport: l}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := dial(t, ctx, e.url, newID(), "")
	if _, err := a.Register(ctx, []string{"lan:192.0.2.1:1"}); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		if p, err := b.Lookup(ctx, a.DeviceID()); err != nil || len(p.Endpoints) != 1 {
			t.Fatalf("lookup %d: %+v %v", i, p, err)
		}
		if _, err := a.Lookup(ctx, b.DeviceID()); err != nil {
			t.Fatal(err)
		}
	}
	tk, err := a.IssueTicket(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := b.RedeemTicket(ctx, tk.Ticket); err != nil || p.DeviceID != a.DeviceID() {
		t.Fatal(p, err)
	}
	for i := range 3 { // both directions, each exactly once
		b.Signal(ctx, a.DeviceID(), proto.SignalPunch, i)
		a.Signal(ctx, b.DeviceID(), proto.SignalPunch, i)
		for _, c := range []*rendezvous.Client{a, b} {
			select {
			case s := <-c.Signals(proto.SignalPunch):
				if string(s.Data) != string(rune('0'+i)) {
					t.Fatalf("signal %d: %s", i, s.Data)
				}
			case <-ctx.Done():
				t.Fatal("signal lost")
			}
		}
	}
	l.check(t)
}

// Relay bytes cross intact, both ways, between an HTTP-only device that
// loses responses and a WebSocket device.
func TestHTTPRelayLossy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	l := &lossy{every: 4}
	a, err := rendezvous.DialWith(ctx, httpURL(e.url), newID(), "", rendezvous.Options{HTTPClient: &http.Client{Transport: l}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := dial(t, ctx, e.url, newID(), "")
	ln, _ := rendezvous.RelayTransport{Client: b}.Listen(ctx, "")
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); accepted <- c }()
	ca, err := rendezvous.RelayTransport{Client: a}.Dial(ctx, b.DeviceID())
	if err != nil {
		t.Fatal(err)
	}
	defer ca.Close()
	cb := <-accepted
	defer cb.Close()

	up, down := make([]byte, 3<<20), make([]byte, 1<<20)
	rand.Read(up)
	rand.Read(down)
	errc := make(chan error, 2)
	go func() { errc <- writeAll(ca, up) }()
	go func() { errc <- writeAll(cb, down) }()
	gotUp, gotDown := make([]byte, len(up)), make([]byte, len(down))
	if _, err := io.ReadFull(cb, gotUp); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(ca, gotDown); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(up, gotUp) || !bytes.Equal(down, gotDown) {
		t.Fatal("relayed bytes differ")
	}
	l.check(t)
	ca.Close() // the other side sees the end
	cb.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := cb.Read(make([]byte, 1)); err == nil {
		t.Fatal("read after close")
	}
}

// With WebSockets blocked, ws:// URLs fall back to HTTP-only mode and a
// file transfer through the relay completes.
func TestWebSocketsBlockedTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	e := startWith(t, cfg, blockWS)
	a, b := newEngine(t), newEngine(t)
	pairEngines(t, ctx, a, b)
	for _, en := range []*engine.Engine{a, b} {
		if err := en.UseRendezvous(ctx, e.url, ""); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(t.TempDir(), "data.bin")
	data := make([]byte, 2<<20)
	rand.Read(data)
	os.WriteFile(src, data, 0o600)
	ln, err := b.Listen(ctx, rendezvous.TransportRelay+":")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	got := make(chan error, 1)
	go func() { _, err := b.ReceiveOnce(ctx, ln, engine.ReceiveOptions{Dest: dest}); got <- err }()
	info, err := a.Send(ctx, engine.SendRequest{Paths: []string{src}, To: []engine.Target{{Peer: "b", Addr: rendezvous.TransportRelay + ":" + b.Identity().ID()}}})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != engine.StateCompleted {
		t.Fatalf("%+v", f)
	}
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	if out, _ := os.ReadFile(filepath.Join(dest, "data.bin")); !bytes.Equal(out, data) {
		t.Fatal("received file differs")
	}
}

// A stream whose client stops asking is closed and forgotten, which ends
// the device's session.
func TestIdleStreamExpires(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a, err := rendezvous.Dial(ctx, httpURL(e.url), newID(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	count := func() (streams, devices int) {
		e.hub.mu.Lock()
		defer e.hub.mu.Unlock()
		return len(e.hub.streams), len(e.hub.devices)
	}
	if s, d := count(); s != 1 || d != 1 {
		t.Fatalf("%d streams, %d devices", s, d)
	}
	e.hub.mu.Lock()
	e.hub.now = func() time.Time { return time.Now().Add(streamIdle + time.Second) }
	e.hub.mu.Unlock()
	e.hub.Expire()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if s, d := count(); s == 0 && d == 0 {
			return
		}
		if time.Now().After(deadline) {
			s, d := count()
			t.Fatalf("after expiry: %d streams, %d devices", s, d)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stuckWriter is a client that never reads its response: Write blocks.
type stuckWriter struct {
	hdr     http.Header
	writing chan struct{}
	release chan struct{}
}

func (s *stuckWriter) Header() http.Header { return s.hdr }
func (s *stuckWriter) WriteHeader(int)     {}
func (s *stuckWriter) Write(b []byte) (int, error) {
	close(s.writing)
	<-s.release
	return len(b), nil
}

// A GET whose client reads slowly doesn't hold the hub's lock while its
// response is written.
func TestStreamGetSlowReader(t *testing.T) {
	e := start(t, config.Defaults(config.SelfHost))
	h := e.hub
	rec := httptest.NewRecorder()
	h.newStream(rec, "192.0.2.1", func(ctx context.Context, s *stream) {
		s.Write(ctx, []byte("frame"))
		<-ctx.Done()
	})
	id := rec.Header().Get(proto.HTTPStreamHeader)
	w := &stuckWriter{hdr: http.Header{}, writing: make(chan struct{}), release: make(chan struct{})}
	defer close(w.release)
	r := httptest.NewRequest(http.MethodGet, "/v1/http/s/"+id+"?after=0", nil)
	r.SetPathValue("id", id)
	go h.streamGet(w, r)
	select {
	case <-w.writing:
	case <-time.After(5 * time.Second):
		t.Fatal("no response was written")
	}
	for range 100 {
		if h.mu.TryLock() {
			h.mu.Unlock()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the hub stays locked while a response is written to a slow client")
}

// One client address can't open streams without bound.
func TestStreamsPerIP(t *testing.T) {
	e := start(t, config.Defaults(config.SelfHost))
	open := func() int {
		res, err := http.Post(httpURL(e.url[:len(e.url)-len("/v1/ws")])+"/v1/http/ws", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for i := range streamsPerIP {
		if got := open(); got != http.StatusCreated {
			t.Fatalf("stream %d: %d", i, got)
		}
	}
	if got := open(); got != http.StatusTooManyRequests {
		t.Fatalf("stream %d: %d, want 429", streamsPerIP+1, got)
	}
}

// TestUnknownStreamsThrottled: guessing stream IDs runs into the same per-IP
// limit as guessing codes.
func TestUnknownStreamsThrottled(t *testing.T) {
	e := start(t, config.Defaults(config.SelfHost))
	get := func() int {
		res, err := http.Get(httpURL(e.url[:len(e.url)-len("/v1/ws")]) + "/v1/http/s/nope")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for i := range redeemMissesPerMinute {
		if got := get(); got != http.StatusNotFound {
			t.Fatalf("lookup %d: %d, want 404", i, got)
		}
	}
	if got := get(); got != http.StatusTooManyRequests {
		t.Fatalf("lookup %d: %d, want 429", redeemMissesPerMinute+1, got)
	}
}

// Shutting down with a device still connected over HTTP must not hang:
// closing that device's stream takes the hub's lock.
func TestCloseWithHTTPOnlyDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a, err := rendezvous.DialWith(ctx, httpURL(e.url), newID(), "", rendezvous.Options{HTTPClient: &http.Client{}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Register(ctx, []string{"lan:192.0.2.1:1"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { e.hub.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		panic("Close hung with an HTTP-only device connected") // t.Fatal would hang again in cleanup
	}
}

// Kicking or replacing a device connected over HTTP must not hang either.
func TestKickAndReplaceHTTPOnlyDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	id := newID()
	connect := func() *rendezvous.Client {
		c, err := rendezvous.DialWith(ctx, httpURL(e.url), id, "", rendezvous.Options{HTTPClient: &http.Client{}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if _, err := c.Register(ctx, []string{"lan:192.0.2.1:1"}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	within := func(what string, f func()) {
		done := make(chan struct{})
		go func() { f(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			panic(what + " hung with an HTTP-only device") // t.Fatal would hang again in cleanup
		}
	}
	a := connect()
	within("reconnect", func() { connect() })
	within("Kick", func() { e.hub.Kick(a.DeviceID(), "test") })
}
