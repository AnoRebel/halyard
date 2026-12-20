// Package web serves the web app: the build copied into site/ at build time
// (bun run embed:web), a directory given by web_dir, or a placeholder page
// when neither exists; and the docs at /docs/ the same way (docs/, bun run
// embed:docs, docs_dir).
package web

import (
	"embed"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

//go:embed all:site
var site embed.FS

//go:embed all:docs
var docs embed.FS

//go:embed placeholder.html
var placeholder []byte

// DocsHandler serves the docs site under /docs/, from dir or the embedded
// build. The docs build writes pages as name.html (built with base URL
// /docs/), so /docs/a/b serves a/b.html.
func DocsHandler(dir string) http.Handler {
	var root fs.FS
	if dir != "" {
		root = os.DirFS(dir)
	} else {
		root, _ = fs.Sub(docs, "docs")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean(strings.TrimPrefix(r.URL.Path, "/docs")), "/")
		for _, c := range []string{p, p + ".html", path.Join(p, "index.html")} {
			if st, err := fs.Stat(root, c); err == nil && !st.IsDir() {
				if strings.HasPrefix(c, "_nuxt/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				f, err := root.Open(c)
				if err != nil {
					http.Error(w, "server error", http.StatusInternalServerError)
					return
				}
				defer f.Close()
				// ServeContent, not FileServer: that redirects .../index.html to .../.
				http.ServeContent(w, r, c, st.ModTime(), f.(io.ReadSeeker))
				return
			}
		}
		if _, err := fs.Stat(root, "index.html"); err != nil {
			http.Error(w, "this server was built without the documentation (bun run embed:docs before building it, or set docs_dir)", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		if b, err := fs.ReadFile(root, "404.html"); err == nil {
			w.Write(b)
		}
	})
}

// Handler serves the web app from dir, or from the embedded build when dir
// is "". Paths under /v1/ (the API) are never the app.
func Handler(dir string) http.Handler {
	h := handler(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		case strings.HasPrefix(r.URL.Path, "/v1/"):
			http.NotFound(w, r)
		default:
			h.ServeHTTP(w, r)
		}
	})
}

func handler(dir string) http.Handler {
	var root fs.FS
	if dir != "" {
		root = os.DirFS(dir)
	} else {
		root, _ = fs.Sub(site, "site")
	}
	if _, err := fs.Stat(root, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(placeholder)
		})
	}
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" || p == "." {
			p = "index.html"
		}
		if _, err := fs.Stat(root, p); err != nil {
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
			// An app route: the app routes it.
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		if strings.HasPrefix(p, "_nuxt/") { // content-hashed names
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if strings.HasSuffix(p, ".webmanifest") { // not in Go's MIME table
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		files.ServeHTTP(w, r)
	})
}
