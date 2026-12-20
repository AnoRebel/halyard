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

func getDocs(t *testing.T, dir, path string) (int, string, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	DocsHandler(dir).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b), rec.Header().Get("Cache-Control")
}

func TestServesDocs(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "user-guide"), 0o755)
	os.MkdirAll(filepath.Join(dir, "_nuxt"), 0o755)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>docs home</p>"), 0o644)
	os.WriteFile(filepath.Join(dir, "user-guide", "codes.html"), []byte("<p>codes</p>"), 0o644)
	os.WriteFile(filepath.Join(dir, "_nuxt", "x1.js"), []byte("js"), 0o644)
	os.WriteFile(filepath.Join(dir, "404.html"), []byte("<p>missing</p>"), 0o644)
	for _, c := range []struct{ path, body string }{
		{"/docs/", "<p>docs home</p>"},
		{"/docs/user-guide/codes", "<p>codes</p>"},
		{"/docs/user-guide/codes.html", "<p>codes</p>"},
		{"/docs/_nuxt/x1.js", "js"},
	} {
		if code, body, _ := getDocs(t, dir, c.path); code != 200 || body != c.body {
			t.Errorf("%s: %d %q", c.path, code, body)
		}
	}
	if _, _, cache := getDocs(t, dir, "/docs/_nuxt/x1.js"); !strings.Contains(cache, "immutable") {
		t.Errorf("asset cache: %q", cache)
	}
	if code, body, _ := getDocs(t, dir, "/docs/nope"); code != 404 || body != "<p>missing</p>" {
		t.Errorf("missing page: %d %q", code, body)
	}
	if code, _, _ := getDocs(t, dir, "/docs/../index.html"); code != 200 {
		t.Errorf("cleaned path: %d", code) // path.Clean keeps it inside the docs
	}
	if code, body, _ := getDocs(t, t.TempDir(), "/docs/"); code != 404 || !strings.Contains(body, "built without the documentation") {
		t.Errorf("no docs build: %d %q", code, body)
	}
}
