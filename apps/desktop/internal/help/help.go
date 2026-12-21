// Package help serves the built-in documentation (the docs site's build,
// copied in by bun run embed:docs) at /docs/ beside the app's own pages, so
// Help works offline.
package help

import (
	"io/fs"
	"net/http"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/AnoRebel/halyard/core/pkg/docsite"
)

const missing = "this build of the app has no documentation (bun run embed:docs before building it)"

// Assets serves docs under /docs/ and everything else from app.
func Assets(app http.Handler, docs fs.FS) http.Handler {
	d := docsite.Handler(docs, missing)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/docs" || strings.HasPrefix(r.URL.Path, "/docs/") {
			d.ServeHTTP(w, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}

// Service opens the documentation in its own window (the window calls it;
// the macOS Help menu too). Attach it to the app before use.
type Service struct {
	docs bool // this build has the docs
	app  *application.App
	mu   sync.Mutex
	win  application.Window
}

// NewService: docs is the embedded build (see Assets).
func NewService(docs fs.FS) *Service { return &Service{docs: docsite.Present(docs)} }

// Attach gives s the app it opens windows in.
func Attach(s *Service, app *application.App) { s.app = app }

// Available reports whether this build has the documentation.
func (s *Service) Available() bool { return s.docs }

// Open shows the documentation window, opening it if it isn't open.
func (s *Service) Open() {
	if !s.docs || s.app == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.win != nil {
		s.win.Show()
		s.win.Focus()
		return
	}
	w := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "help", Title: "Halyard help", URL: "/docs/", Width: 1100, Height: 800, MinWidth: 480, MinHeight: 400,
	})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		s.mu.Lock()
		s.win = nil
		s.mu.Unlock()
	})
	s.win = w
}
