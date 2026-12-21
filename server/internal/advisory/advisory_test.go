package advisory

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

func feed(t *testing.T, m *update.Manifest) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(m)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/stable/latest.json"
}

func TestCheck(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	ctx := context.Background()

	crit := &update.Manifest{SchemaVersion: 1, Version: "1.3.0", Notes: "fixes a relay bug", Metadata: map[string]any{"critical": true}}
	a := New(feed(t, crit), "1.2.0", log).Check(ctx)
	if a.Available != "1.3.0" || !a.Critical || a.Notes == "" || a.CheckedAt.IsZero() {
		t.Fatalf("critical: %+v", a)
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "available=1.3.0") {
		t.Fatalf("not logged as a warning: %s", logs.String())
	}

	logs.Reset()
	a = New(feed(t, &update.Manifest{SchemaVersion: 1, Version: "1.2.1"}), "1.2.0", log).Check(ctx)
	if a.Available != "1.2.1" || a.Critical || !strings.Contains(logs.String(), "level=INFO") {
		t.Fatalf("ordinary: %+v %s", a, logs.String())
	}

	c := New(feed(t, &update.Manifest{SchemaVersion: 1, Version: "1.2.0"}), "1.2.0", log)
	if a := c.Check(ctx); a.Available != "" || a.Problem != "" {
		t.Fatalf("up to date: %+v", a)
	}
	if c.Last().CheckedAt.IsZero() {
		t.Fatal("Last didn't keep the result")
	}

	if a := New(feed(t, nil), "1.2.0", log).Check(ctx); a.Problem == "" || a.Available != "" {
		t.Fatalf("missing manifest: %+v", a)
	}
}
