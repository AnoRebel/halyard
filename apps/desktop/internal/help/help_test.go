package help

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAssets(t *testing.T) {
	docs := fstest.MapFS{
		"index.html":               {Data: []byte("docs home")},
		"user-guide/networks.html": {Data: []byte("networks")},
		"_nuxt/entry.js":           {Data: []byte("js")},
	}
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("app " + r.URL.Path)) })
	h := Assets(app, docs)
	for path, want := range map[string]string{
		"/":                         "app /",
		"/settings":                 "app /settings",
		"/docsy":                    "app /docsy", // not the docs
		"/docs/":                    "docs home",
		"/docs/user-guide/networks": "networks",
		"/docs/_nuxt/entry.js":      "js",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if got := rec.Body.String(); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	rec := httptest.NewRecorder()
	Assets(app, fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequest("GET", "/docs/", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "embed:docs") {
		t.Fatalf("a build without docs says so: %d %s", rec.Code, rec.Body)
	}
}
