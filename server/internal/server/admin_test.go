package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/update"
	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/AnoRebel/halyard/server/internal/advisory"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

const adminToken = "admin-test-token"

type live struct {
	url string // http://host
	st  *store.Store
	srv *Server
}

func startLive(t *testing.T, cfg config.Config) *live {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, st, slog.New(slog.DiscardHandler))
	hs := httptest.NewServer(s)
	t.Cleanup(func() { s.Hub.Close(); hs.Close(); st.Close() })
	return &live{url: hs.URL, st: st, srv: s}
}

func (l *live) ws() string { return "ws" + strings.TrimPrefix(l.url, "http") + "/v1/ws" }

func (l *live) do(t *testing.T, method, path, token string, body any) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, l.url+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func newIdentity() identity.Identity {
	seed := make([]byte, 32)
	rand.Read(seed)
	return identity.FromSeed(seed)
}

func errCode(err error) string {
	var se *rendezvous.ServerError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

func TestAdminAuth(t *testing.T) {
	off := startLive(t, config.Defaults(config.SelfHost))
	if code, _ := off.do(t, "GET", "/v1/admin/bans", "anything", nil); code != http.StatusNotFound {
		t.Fatalf("admin API without admin_token: %d", code)
	}
	cfg := config.Defaults(config.SelfHost)
	cfg.AdminToken = adminToken
	l := startLive(t, cfg)
	for _, tok := range []string{"", "wrong"} {
		if code, _ := l.do(t, "GET", "/v1/admin/bans", tok, nil); code != http.StatusUnauthorized {
			t.Fatalf("token %q: %d", tok, code)
		}
		if code, _ := l.do(t, "PUT", "/v1/admin/bans/x", tok, nil); code != http.StatusUnauthorized {
			t.Fatalf("ban with token %q: %d", tok, code)
		}
	}
	if code, body := l.do(t, "GET", "/v1/admin/bans", adminToken, nil); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatal(code, body)
	}
}

// A ban disconnects the device, ends its relays, and refuses it until lifted.
func TestAdminBan(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.AdminToken = adminToken
	l := startLive(t, cfg)
	id := newIdentity()
	a, err := rendezvous.Dial(ctx, l.ws(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	// The displayed form (grouped, any case) names the same device.
	if code, body := l.do(t, "PUT", "/v1/admin/bans/"+strings.ToUpper(identity.Display(id.ID())), adminToken, map[string]string{"reason": "abuse"}); code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	select {
	case <-a.Done():
	case <-ctx.Done():
		t.Fatal("banned device still connected")
	}
	if _, err := rendezvous.Dial(ctx, l.ws(), id, ""); errCode(err) != proto.CodeForbidden {
		t.Fatalf("banned reconnect: %v", err)
	}
	if code, body := l.do(t, "GET", "/v1/admin/bans", adminToken, nil); code != 200 || !strings.Contains(body, `"reason":"abuse"`) {
		t.Fatal(code, body)
	}
	if code, _ := l.do(t, "DELETE", "/v1/admin/bans/"+id.ID(), adminToken, nil); code != http.StatusNoContent {
		t.Fatal(code)
	}
	if code, _ := l.do(t, "DELETE", "/v1/admin/bans/"+id.ID(), adminToken, nil); code != http.StatusNotFound {
		t.Fatal("unban twice:", code)
	}
	b, err := rendezvous.Dial(ctx, l.ws(), id, "")
	if err != nil {
		t.Fatalf("after unban: %v", err)
	}
	b.Close()
}

// Run-time settings change the public limits, what is enforced, and the
// usage retention.
func TestAdminSettings(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.AdminToken = adminToken
	l := startLive(t, cfg)
	old, recent := store.Day(time.Now().AddDate(0, 0, -10)), store.Day(time.Now())
	l.st.AddUsage(ctx, old, "ip:x", 1)
	l.st.AddUsage(ctx, recent, "ip:x", 1)

	set := Settings{Limits: Limits{ConcurrentRelays: 1}, UsageRetentionDays: 7}
	if code, body := l.do(t, "PUT", "/v1/admin/settings", adminToken, set); code != 200 {
		t.Fatal(code, body)
	}
	if _, body := l.do(t, "GET", "/v1/config", "", nil); !strings.Contains(body, `"concurrent_relays":1`) {
		t.Fatal(body)
	}
	if n, _ := l.st.Usage(ctx, old, "ip:x"); n != 0 {
		t.Fatal("usage older than the retention kept")
	}
	if n, _ := l.st.Usage(ctx, recent, "ip:x"); n != 1 {
		t.Fatal("recent usage pruned")
	}
	a, _ := rendezvous.Dial(ctx, l.ws(), newIdentity(), "")
	b, _ := rendezvous.Dial(ctx, l.ws(), newIdentity(), "")
	defer a.Close()
	defer b.Close()
	if _, err := a.OpenRelay(ctx, "s1", b.DeviceID(), "e2e"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.OpenRelay(ctx, "s2", b.DeviceID(), "e2e"); errCode(err) != proto.CodeQuota {
		t.Fatalf("second relay after setting a limit of 1: %v", err)
	}
	for _, bad := range []any{
		map[string]any{"limits": map[string]any{"day_bytes": -1}},
		map[string]any{"limits": map[string]any{}, "typo": 1},
	} {
		if code, _ := l.do(t, "PUT", "/v1/admin/settings", adminToken, bad); code != http.StatusBadRequest {
			t.Fatalf("%v accepted: %d", bad, code)
		}
	}
}

func TestAdminAdvisory(t *testing.T) {
	cfg := config.Defaults(config.SelfHost)
	cfg.AdminToken = adminToken
	l := startLive(t, cfg)

	// advisory_check off: reported as such.
	if code, body := l.do(t, "GET", "/v1/admin/advisory", adminToken, nil); code != 200 || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("off: %d %s", code, body)
	}

	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(update.Manifest{SchemaVersion: 1, Version: "99.0.0", Metadata: map[string]any{"critical": true}})
	}))
	defer feed.Close()
	l.srv.Advisory = advisory.New(feed.URL+"/stable/latest.json", version.Version, slog.New(slog.DiscardHandler))
	l.srv.Advisory.Check(context.Background())
	code, body := l.do(t, "GET", "/v1/admin/advisory", adminToken, nil)
	var got AdvisoryStatus
	json.Unmarshal([]byte(body), &got)
	if code != 200 || !got.Enabled || got.Available != "99.0.0" || !got.Critical || got.Current != version.Version {
		t.Fatalf("advisory: %d %s", code, body)
	}
	if code, _ := l.do(t, "GET", "/v1/admin/advisory", "", nil); code != 401 {
		t.Fatalf("without the admin token: %d", code)
	}
}
