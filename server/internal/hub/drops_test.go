package hub

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// cutPatch makes the first PATCH fail halfway through its body, as a
// dropped connection would.
type cutPatch struct{ cut atomic.Bool }

func (c *cutPatch) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPatch && c.cut.CompareAndSwap(false, true) {
		half := r.ContentLength / 2
		r.Body = io.NopCloser(io.MultiReader(io.LimitReader(r.Body, half), errReader{}))
	}
	return http.DefaultTransport.RoundTrip(r)
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection lost") }

func TestDropUploadDownload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	alice, bob := newID(), newID()
	a, b := dial(t, ctx, e.url, alice, ""), dial(t, ctx, e.url, bob, "")
	data := bytes.Repeat([]byte("ciphertext-ish "), 300_000) // 4.5 MB

	d, err := a.CreateDrop(ctx, int64(len(data)), bob.ID(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := b.ListDrops(ctx); len(l) != 0 {
		t.Fatal("incomplete drop listed")
	}
	if _, err := http.Get(d.URL); err != nil {
		t.Fatal(err)
	} else if res, _ := http.Get(d.URL); res.StatusCode != http.StatusConflict {
		t.Fatal("incomplete drop served:", res.Status)
	}
	cp := &cutPatch{}
	if err := rendezvous.UploadDrop(ctx, &http.Client{Transport: cp}, d, bytes.NewReader(data), int64(len(data)), nil); err != nil {
		t.Fatal(err)
	}
	if !cp.cut.Load() {
		t.Fatal("no upload was cut")
	}
	l, err := b.ListDrops(ctx)
	if err != nil || len(l) != 1 || l[0].ID != d.ID || l[0].From != alice.ID() || l[0].Size != int64(len(data)) {
		t.Fatalf("%+v %v", l, err)
	}
	// Resume a download that already has its first 1000 bytes.
	path := filepath.Join(t.TempDir(), "drop")
	os.WriteFile(path, data[:1000], 0o600)
	if err := rendezvous.DownloadDrop(ctx, nil, l[0].URL, path, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) {
		t.Fatal("downloaded drop differs")
	}

	stranger := dial(t, ctx, e.url, newID(), "")
	if err := stranger.DeleteDrop(ctx, d.ID); code(err) != proto.CodeNotFound {
		t.Fatal("stranger deleted:", err)
	}
	if err := b.DeleteDrop(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if res, _ := http.Get(d.URL); res.StatusCode != http.StatusNotFound {
		t.Fatal("deleted drop served:", res.Status)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "drops", d.ID)); !os.IsNotExist(err) {
		t.Fatal("file left behind")
	}
}

func TestDropUploadRules(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a := dial(t, ctx, e.url, newID(), "")
	d, err := a.CreateDrop(ctx, 10, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	patch := func(token, offset, ctype string, body string) int {
		req, _ := http.NewRequest(http.MethodPatch, d.URL, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("Upload-Offset", offset)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	const ct = "application/offset+octet-stream"
	for name, tc := range map[string]struct {
		token, offset, ctype, body string
		want                       int
	}{
		"wrong token":  {"nope", "0", ct, "abc", http.StatusUnauthorized},
		"wrong offset": {d.Token, "3", ct, "abc", http.StatusConflict},
		"content type": {d.Token, "0", "text/plain", "abc", http.StatusUnsupportedMediaType},
		"too long":     {d.Token, "0", ct, "0123456789X", http.StatusRequestEntityTooLarge},
	} {
		if got := patch(tc.token, tc.offset, tc.ctype, tc.body); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
	// "too long" kept the 10 bytes that fit: the drop is complete.
	res, _ := http.Get(d.URL)
	got, _ := io.ReadAll(res.Body)
	if string(got) != "0123456789" {
		t.Fatalf("%s %q", res.Status, got)
	}
}

func TestDropQuotas(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{SessionBytes: 1000, DropStorage: 1500, DropTTL: config.Duration(time.Hour)}))
	a := dial(t, ctx, e.url, newID(), "")
	_, err := a.CreateDrop(ctx, 1001, "", 0)
	wantQuota(t, err, "at most")
	d, err := a.CreateDrop(ctx, 1000, "", 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if d.Expires.After(time.Now().Add(time.Hour + time.Minute)) {
		t.Fatal("TTL not capped:", d.Expires)
	}
	_, err = a.CreateDrop(ctx, 600, "", 0)
	wantQuota(t, err, "storage is full")

	// Expiry removes the drop and frees its space.
	e.hub.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	e.hub.expireDrops(ctx)
	if _, ok, _ := e.st.GetDrop(ctx, d.ID); ok {
		t.Fatal("expired drop kept")
	}
	e.hub.now = time.Now
	if _, err := a.CreateDrop(ctx, 600, "", 0); err != nil {
		t.Fatal("space not freed:", err)
	}
}

func TestDropDayQuota(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{DayBytes: 500}))
	a := dial(t, ctx, e.url, newID(), "")
	d, err := a.CreateDrop(ctx, 1000, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	err = rendezvous.UploadDrop(ctx, nil, d, bytes.NewReader(make([]byte, 1000)), 1000, nil)
	if err == nil || !strings.Contains(err.Error(), "daily") {
		t.Fatal("upload over the daily limit:", err)
	}
	_, err = a.CreateDrop(ctx, 10, "", 0)
	wantQuota(t, err, "daily")
}

// Downloads count against the downloader's address too.
func TestDropDownloadCharged(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, quotaCfg(config.Quota{DayBytes: 1500}))
	a := dial(t, ctx, e.url, newID(), "")
	d, err := a.CreateDrop(ctx, 1000, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := rendezvous.UploadDrop(ctx, nil, d, bytes.NewReader(make([]byte, 1000)), 1000, nil); err != nil {
		t.Fatal(err)
	}
	get := func() (int, int) {
		res, err := http.Get(d.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, len(b)
	}
	if code, n := get(); code != http.StatusOK || n != 1000 {
		t.Fatalf("first download: %d, %d bytes", code, n)
	}
	if code, _ := get(); code != http.StatusForbidden { // 1000 up + 1000 down > 1500
		t.Fatalf("download over the daily limit: %d", code)
	}
}

// TestEngineDrops: a sealed drop reaches a paired device after the sender
// has gone offline; a link drop opens on a device with no server
// connection at all. The server only ever holds ciphertext.
func TestEngineDrops(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	e := start(t, cfg)
	a, b := newEngine(t), newEngine(t)
	pairEngines(t, ctx, a, b)
	for _, en := range []*engine.Engine{a, b} {
		if err := en.UseRendezvous(ctx, e.url, ""); err != nil {
			t.Fatal(err)
		}
	}
	marker := strings.Repeat("plaintext marker ", 50_000)
	src := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(src, []byte(marker), 0o600)

	link, err := a.SendDrop(ctx, engine.DropRequest{Text: "door code 4711"})
	if err != nil || link.Link == "" {
		t.Fatal(link, err)
	}
	sealed, err := a.SendDrop(ctx, engine.DropRequest{Paths: []string{src}, To: "b"})
	if err != nil || sealed.Link != "" || sealed.To != b.Identity().ID() {
		t.Fatal(sealed, err)
	}
	stored, _ := os.ReadFile(filepath.Join(e.dir, "drops", sealed.ID))
	if len(stored) == 0 || bytes.Contains(stored, []byte("plaintext marker")) {
		t.Fatal("drop on the server is not ciphertext")
	}
	a.Close() // the sender goes offline

	dest := t.TempDir()
	res, err := b.ReceiveDrop(ctx, engine.DropFetch{Ref: sealed.ID[:6], Dest: dest, Collision: journal.CollisionRename})
	if err != nil || !res.Complete {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "notes.txt")); string(got) != marker {
		t.Fatal("received file differs")
	}
	if l, _ := b.ListDrops(ctx); len(l) != 0 {
		t.Fatal("received drop still on the server:", l)
	}

	c := newEngine(t) // not paired, no server
	res, err = c.ReceiveDrop(ctx, engine.DropFetch{Ref: link.Link, Dest: t.TempDir()})
	if err != nil || res.Text == nil || res.Text.Data != "door code 4711" {
		t.Fatal(res, err)
	}
	_, key, _ := strings.Cut(link.Link, "#")
	if strings.Contains(e.logs.String(), key) {
		t.Fatal("link key reached the server's log")
	}
	if _, err := c.ReceiveDrop(ctx, engine.DropFetch{Ref: sealed.ID}); !errors.Is(err, engine.ErrNoServer) {
		t.Fatal("ID without a server:", err)
	}
}

// An upload whose bytes can't be made durable fails, and the offset it
// reports is the one stored.
func TestDropUploadSyncFails(t *testing.T) {
	if _, err := os.Stat("/dev/null"); err != nil {
		t.Skip("needs /dev/null, which can't be synced")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := start(t, config.Defaults(config.SelfHost))
	a := dial(t, ctx, e.url, newID(), "")
	d, err := a.CreateDrop(ctx, 3, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.dir, "drops", d.ID)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", path); err != nil {
		t.Skip(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	if f.Sync() == nil {
		t.Skip("this system syncs /dev/null")
	}
	req, _ := http.NewRequest(http.MethodPatch, d.URL, strings.NewReader("abc"))
	req.Header.Set("Authorization", "Bearer "+d.Token)
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Content-Type", "application/offset+octet-stream")
	req.Header.Set("Upload-Offset", "0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusInternalServerError || res.Header.Get("Upload-Offset") != "0" {
		t.Fatalf("%s, Upload-Offset %q", res.Status, res.Header.Get("Upload-Offset"))
	}
}

// TestDropRateShared: every request one address makes for a drop shares one
// rate, so parallel range requests don't multiply the bandwidth.
func TestDropRateShared(t *testing.T) {
	cfg := config.Defaults(config.SelfHost)
	cfg.Quota.Bandwidth = 1 << 20
	h := New(cfg, nil, slog.New(slog.DiscardHandler))
	h.mu.Lock()
	defer h.mu.Unlock()
	a, b := h.dropBandwidthLocked("192.0.2.1", "d1"), h.dropBandwidthLocked("192.0.2.1", "d1")
	if a == nil || a != b {
		t.Fatal("two requests for one drop got different rates")
	}
	if h.dropBandwidthLocked("192.0.2.2", "d1") == a || h.dropBandwidthLocked("192.0.2.1", "d2") == a {
		t.Fatal("another address or drop shares the rate")
	}
}

// shortWriter accepts only the first few bytes, like a client that went away.
type shortWriter struct {
	http.ResponseWriter
	left int
}

func (s *shortWriter) Write(b []byte) (int, error) {
	n := min(len(b), s.left)
	s.left -= n
	if n < len(b) {
		return n, errors.New("client gone")
	}
	return n, nil
}

// Only bytes actually sent are charged to the downloader.
func TestDropChargesOnlySentBytes(t *testing.T) {
	h := New(config.Defaults(config.SelfHost), nil, slog.New(slog.DiscardHandler))
	mw := &meteredWriter{ResponseWriter: &shortWriter{httptest.NewRecorder(), 100}, h: h, ctx: context.Background(), ip: "192.0.2.1"}
	if _, err := mw.Write(make([]byte, uploadBlock)); err == nil {
		t.Fatal("short write not reported")
	}
	if mw.pending != 100 {
		t.Fatalf("%d bytes to charge, want 100", mw.pending)
	}
}

// Bytes the database failed to record are charged again at the end, not lost.
func TestDropChargeKeptOnDatabaseError(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.Close() // every write now fails
	cfg := config.Defaults(config.SelfHost)
	cfg.Quota.DayBytes = 1 << 30
	h := New(cfg, st, slog.New(slog.DiscardHandler))
	mw := &meteredWriter{ResponseWriter: httptest.NewRecorder(), h: h, ctx: context.Background(), ip: "192.0.2.1"}
	if _, err := mw.Write(make([]byte, uploadBlock)); err == nil {
		t.Fatal("database error not reported")
	}
	if mw.pending != uploadBlock {
		t.Fatalf("%d bytes left to charge, want %d", mw.pending, uploadBlock)
	}
}
