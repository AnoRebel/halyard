package web

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func get(t *testing.T, dir, path string) (int, string, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler(dir).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b), rec.Header().Get("Cache-Control")
}

// Without a web build the server still answers, with the placeholder.
func TestPlaceholder(t *testing.T) {
	if _, err := os.Stat("site/index.html"); err == nil {
		t.Skip("a web build is embedded")
	}
	if code, body, _ := get(t, "", "/"); code != 200 || !strings.Contains(body, "built without the web app") {
		t.Fatal(code, body)
	}
}

func TestServesBuild(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "_nuxt"), 0o755)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>app</p>"), 0o644)
	os.WriteFile(filepath.Join(dir, "_nuxt", "a1b2.js"), []byte("js"), 0o644)
	if code, body, _ := get(t, dir, "/"); code != 200 || body != "<p>app</p>" {
		t.Fatal(code, body)
	}
	if code, body, cache := get(t, dir, "/_nuxt/a1b2.js"); code != 200 || body != "js" || !strings.Contains(cache, "immutable") {
		t.Fatal(code, body, cache)
	}
	if code, body, _ := get(t, dir, "/receive/abc"); code != 200 || body != "<p>app</p>" { // app route
		t.Fatal(code, body)
	}
	os.WriteFile(filepath.Join(dir, "manifest.webmanifest"), []byte("{}"), 0o644)
	mreq := httptest.NewRequest("GET", "/manifest.webmanifest", nil)
	mrec := httptest.NewRecorder()
	Handler(dir).ServeHTTP(mrec, mreq)
	if ct := mrec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Fatal("manifest type:", ct)
	}
	if code, _, _ := get(t, dir, "/missing.js"); code != 404 {
		t.Fatal("missing asset:", code)
	}
	if code, _, _ := get(t, dir, "/v1/nothing"); code != 404 {
		t.Fatal("unknown API path served the app:", code)
	}
	rec := httptest.NewRecorder()
	Handler(dir).ServeHTTP(rec, httptest.NewRequest("POST", "/", nil))
	if rec.Code != 405 {
		t.Fatal("POST:", rec.Code)
	}
}
