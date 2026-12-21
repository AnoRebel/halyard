// Package docsite serves the documentation site's static build (apps/docs,
// generated with base URL /docs/) under /docs/: the server and the desktop
// app both embed it. The build writes pages as name.html, so /docs/a/b
// serves a/b.html.
package docsite

import (
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Handler serves root under /docs/. When root has no index.html (a build
// without the docs), every request gets missing as a 404.
func Handler(root fs.FS, missing string) http.Handler {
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
		if !Present(root) {
			http.Error(w, missing, http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		if b, err := fs.ReadFile(root, "404.html"); err == nil {
			w.Write(b)
		}
	})
}

// Present reports whether root holds a docs build.
func Present(root fs.FS) bool {
	_, err := fs.Stat(root, "index.html")
	return err == nil
}
