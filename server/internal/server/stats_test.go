package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/hub"
)

// The admin stats routes need the admin token; /metrics on the main
// listener exists only with metrics_on_main and needs the admin token too;
// on its own listener, the metrics token.
func TestStatsAdminAndMetrics(t *testing.T) {
	cfg := config.Defaults(config.SelfHost)
	cfg.AdminToken = adminToken
	l := startLive(t, cfg)
	if code, _ := l.do(t, "GET", "/v1/admin/stats", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("stats without token: %d", code)
	}
	if code, body := l.do(t, "GET", "/v1/admin/stats", adminToken, nil); code != 200 || !strings.Contains(body, `"enabled":false`) || !strings.Contains(body, `"counters":[]`) {
		t.Fatalf("stats: %d %s", code, body)
	}
	if code, body := l.do(t, "PUT", "/v1/admin/stats", adminToken, hub.StatsSettings{Enabled: true}); code != 200 || !l.srv.Hub.StatsSettings().Enabled {
		t.Fatalf("turn on: %d %s", code, body)
	}
	if err := l.st.AddStat(t.Context(), "2026-12-21", "relay", "e2e", "ended", 10); err != nil {
		t.Fatal(err)
	}
	if code, body := l.do(t, "GET", "/v1/admin/stats", adminToken, nil); code != 200 || !strings.Contains(body, `"path":"relay"`) {
		t.Fatalf("stats after a session: %d %s", code, body)
	}
	if code, _ := l.do(t, "DELETE", "/v1/admin/stats", adminToken, nil); code != http.StatusNoContent {
		t.Fatalf("clear: %d", code)
	}
	if rows, _ := l.st.Stats(t.Context()); len(rows) != 0 {
		t.Fatalf("after clear: %+v", rows)
	}
	if _, body := l.do(t, "GET", "/metrics", adminToken, nil); strings.Contains(body, "halyard_") { // the web app answers instead
		t.Fatal("/metrics on the main listener without metrics_on_main")
	}

	cfg.Stats.MetricsOnMain = true
	m := startLive(t, cfg)
	if code, _ := m.do(t, "GET", "/metrics", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("/metrics without the admin token: %d", code)
	}
	if code, body := m.do(t, "GET", "/metrics", adminToken, nil); code != 200 || !strings.Contains(body, "halyard_sessions_all_total 0") {
		t.Fatalf("/metrics: %d %s", code, body)
	}

	h := m.srv.Hub.MetricsHandler("metrics-secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("separate listener without its token: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("Authorization", "Bearer metrics-secret")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "# TYPE halyard_relays_open gauge") {
		t.Fatalf("separate listener: %d %s", rec.Code, rec.Body.String())
	}
}
