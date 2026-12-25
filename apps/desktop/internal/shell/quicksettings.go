package shell

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"

	"github.com/AnoRebel/halyard/apps/desktop/internal/filemenu"
)

// QuickView is the quick send settings as the window shows them.
type QuickView struct {
	MenuOffered bool   `json:"menuOffered"` // this system's file manager menus can be changed
	Menu        bool   `json:"menu"`        // "Send with Halyard" is in them
	Shortcut    string `json:"shortcut"`    // "Ctrl+Alt+S"; "" is none
	// Suggested: the desktop, not Halyard, decides the shortcut's keys
	// (Wayland), or doesn't support them at all.
	Suggested bool `json:"suggested"`
}

// QuickSettings returns the quick send settings.
func (s *Shell) QuickSettings() QuickView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return QuickView{MenuOffered: filemenu.Offered, Menu: filemenu.On(), Shortcut: s.settings.Shortcut,
		Suggested: runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != ""}
}

// SetFileMenu adds "Send with Halyard" to the file managers' menus, or
// removes it.
func (s *Shell) SetFileMenu(on bool) error { return filemenu.Set(on) }

// SetShortcut makes keys open quick send from any program; "" is none. One
// the system refuses is not saved, and the one before stays.
func (s *Shell) SetShortcut(keys string) error {
	if keys != "" && !validShortcut(keys) {
		return fmt.Errorf("a shortcut needs Ctrl, Alt or Super (Cmd on macOS) and one more key, not %q", keys)
	}
	s.mu.Lock()
	old := s.settings.Shortcut
	s.mu.Unlock()
	if keys == old {
		return nil
	}
	if keys != "" {
		if err := s.app.GlobalShortcut.Register(keys, s.openQuick); err != nil {
			return err
		}
	}
	if old != "" {
		if err := s.app.GlobalShortcut.Unregister(old); err != nil {
			log.Printf("the shortcut before: %v", err) // it was never taken, for one
		}
	}
	return s.save(func(st *Settings) { st.Shortcut = keys })
}

// validShortcut refuses keys that would take plain typing away from every
// other program.
func validShortcut(keys string) bool {
	parts := strings.Split(strings.ToLower(keys), "+")
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl", "alt", "super", "cmd", "option":
			return parts[len(parts)-1] != ""
		}
	}
	return false
}

func (s *Shell) openQuick() {
	if s.QuickSend != nil {
		s.QuickSend()
	}
}

// StartQuick takes the saved shortcut again, and points the file managers'
// entries at this copy in case it was moved. Not a method, so the page can't
// call it.
func StartQuick(s *Shell) {
	if k := s.settings.Shortcut; validShortcut(k) {
		if err := s.app.GlobalShortcut.Register(k, s.openQuick); err != nil {
			log.Printf("the quick send shortcut: %v", err)
		}
	}
	if filemenu.On() {
		if err := filemenu.Set(true); err != nil {
			log.Printf("file manager menus: %v", err)
		}
	}
}
