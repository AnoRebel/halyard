// Package quick is the small window that sends one thing without opening the
// main one: from the tray, a second launch with files, or files dropped on it.
package quick

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// SendArg starts Halyard (or tells the running one) to send the files after
// it: halyard-desktop --send FILE...
const SendArg = "--send"

// EventAdded tells the open window to Take what was added.
const EventAdded = "halyard:quick"

// showAnyway shows the window even if its page never says it is ready.
const showAnyway = 3 * time.Second

// Files returns the files after SendArg, made absolute from dir. ok is
// whether SendArg is there at all; files that don't exist are left out.
func Files(args []string, dir string) (files []string, ok bool) {
	i := slices.Index(args, SendArg)
	if i < 0 {
		return nil, false
	}
	for _, f := range args[i+1:] {
		if !filepath.IsAbs(f) {
			f = filepath.Join(dir, f)
		}
		if _, err := os.Stat(f); err == nil {
			files = append(files, f)
		}
	}
	return files, true
}

// Service opens the window and hands its page what to send.
type Service struct {
	app  *application.App
	look func(*application.WebviewWindowOptions)

	mu    sync.Mutex
	files []string
	asked bool // Open was called before Attach
	win   application.Window
}

// Attach gives s the app; look sets a window's background as the main one's.
// It opens the window if a second launch asked for it meanwhile.
func Attach(s *Service, app *application.App, look func(*application.WebviewWindowOptions)) {
	s.mu.Lock()
	s.app, s.look = app, look
	asked := s.asked
	s.mu.Unlock()
	if asked {
		Open(s, nil)
	}
}

// Open shows the window with files added to what it holds.
func Open(s *Service, files []string) {
	s.mu.Lock()
	s.files = append(s.files, files...)
	if s.app == nil { // still starting
		s.asked = true
		s.mu.Unlock()
		return
	}
	w := s.win
	if w == nil {
		w = s.create()
		s.win = w
		s.mu.Unlock()
		time.AfterFunc(showAnyway, func() { s.show(w) })
		return
	}
	s.mu.Unlock()
	s.app.Event.Emit(EventAdded)
	s.show(w)
}

func (s *Service) create() application.Window {
	o := application.WebviewWindowOptions{
		Name: "quick", Title: "Send with Halyard", URL: "/quick/", // with the slash: the asset server refuses a folder without
		Width: 440, Height: 600, MinWidth: 340, MinHeight: 420,
		EnableFileDrop: true, Hidden: true,
	}
	s.look(&o)
	w := s.app.Window.NewWithOptions(o)
	w.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		Open(s, e.Context().DroppedFiles())
	})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.win == w {
			s.win, s.files = nil, nil
		}
	})
	return w
}

// show shows w unless it was closed meanwhile.
func (s *Service) show(w application.Window) {
	s.mu.Lock()
	open := s.win == w
	s.mu.Unlock()
	if open {
		w.Show()
		w.Focus()
	}
}

// Ready shows the window; its page calls it once it has painted.
func (s *Service) Ready() {
	s.mu.Lock()
	w := s.win
	s.mu.Unlock()
	if w != nil {
		s.show(w)
	}
}

// Take returns the files added since the last call.
func (s *Service) Take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.files
	s.files = nil
	return f
}
