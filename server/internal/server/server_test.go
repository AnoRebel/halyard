package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

func newServer(t *testing.T, cfg config.Config) *Server {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(cfg, st, slog.New(slog.DiscardHandler))
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b)
}

func TestHealthAndVersion(t *testing.T) {
	s := newServer(t, config.Defaults(config.SelfHost))
	if code, body := get(t, s, "/healthz"); code != 200 || !strings.Contains(body, `"ok"`) {
		t.Fatal(code, body)
	}
	if code, body := get(t, s, "/version"); code != 200 || !strings.Contains(body, `"version"`) {
		t.Fatal(code, body)
	}
}

// The demo's limits are public; secrets are not.
func TestPublicConfig(t *testing.T) {
	cfg := config.Defaults(config.Demo)
	cfg.Token, cfg.AdminToken = "instance-secret", "admin-secret"
	code, body := get(t, newServer(t, cfg), "/v1/config")
	if code != 200 || strings.Contains(body, "secret") {
		t.Fatal(code, body)
	}
	var pc PublicConfig
	json.Unmarshal([]byte(body), &pc)
	if pc.Profile != "demo" || !pc.TokenRequired || pc.Limits.SessionBytes != 500e6 || pc.Limits.RelayTTLSeconds != 3600 {
		t.Fatalf("%+v", pc)
	}
	_, body = get(t, newServer(t, config.Defaults(config.SelfHost)), "/v1/config")
	json.Unmarshal([]byte(body), &pc)
	if pc.Limits != (Limits{}) || pc.TokenRequired {
		t.Fatalf("self-host should be unlimited and open: %+v", pc)
	}
}
