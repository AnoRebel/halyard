// Package shell is the desktop app's tray, what closing the window does,
// opening at login, and Do not disturb. The rules are plain functions
// (decide, BuildMenu, Tooltip, tomorrow) so they are tested without a
// desktop; tray.go applies them to Wails.
package shell

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// SettingsFile holds the desktop app's own settings, in the state directory.
const SettingsFile = "desktop.json"

// What closing the window does.
const (
	CloseAsk  = ""     // not chosen yet: ask the first time
	CloseTray = "tray" // hide; keep running in the tray
	CloseQuit = "quit" // quit the app
)

// Settings are remembered between runs. Opening at login is asked of the
// platform instead, so a registration removed by hand shows as off.
type Settings struct {
	Close       string    `json:"close,omitempty"`
	StartInTray bool      `json:"start_in_tray"` // when opened at login; on unless turned off
	MutedUntil  time.Time `json:"muted_until,omitzero"`
	// Canvas is the active look's page background (#rrggbb), the window's
	// colour before the page paints, so a light look doesn't flash dark.
	Canvas string `json:"canvas,omitempty"`
	// Clock is how the tray shows times, as the page resolved its time
	// format setting: Clock12 or Clock24 (until it reports, 24-hour).
	Clock string `json:"clock,omitempty"`
	// Translucent lets what is behind the window show through its page
	// background. A window's type is fixed when it is made, so a change
	// applies at the next start.
	Translucent bool `json:"translucent,omitempty"`
	// Sharp leaves what shows through a translucent window unblurred, also
	// from the next start.
	Sharp bool `json:"sharp,omitempty"`
	// Opacity is how much of a translucent window's page background covers
	// what's behind, in percent (MinOpacity to 100); 0 is the look's default.
	Opacity int `json:"opacity,omitempty"`
	// Shortcut opens quick send from any program ("Ctrl+Alt+S"); "" is none.
	Shortcut string `json:"shortcut,omitempty"`
}

// MinOpacity keeps the page from vanishing into what is behind it.
const MinOpacity = 50

// The tray's clocks (Settings.Clock).
const (
	Clock12 = "12h"
	Clock24 = "24h"
)

// DefaultCanvas is the Halyard look's dark canvas, used until a look has
// reported its own.
const DefaultCanvas = "#0e1014"

// CanvasRGB parses a #rrggbb colour; anything else gives DefaultCanvas.
func CanvasRGB(hex string) (r, g, b uint8) {
	if !validCanvas(hex) {
		hex = DefaultCanvas
	}
	var v [3]uint8
	for i := range v {
		n, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		v[i] = uint8(n)
	}
	return v[0], v[1], v[2]
}

func validCanvas(hex string) bool {
	if len(hex) != 7 || hex[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(hex[1:], 16, 32)
	return err == nil
}

// LoadSettings reads the settings; a missing file is the defaults.
func LoadSettings(stateDir string) (Settings, error) {
	s := Settings{StartInTray: true}
	b, err := os.ReadFile(filepath.Join(stateDir, SettingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{StartInTray: true}, err
	}
	if s.Close != CloseTray && s.Close != CloseQuit {
		s.Close = CloseAsk // anything unknown is not a choice anyone made
	}
	return s, nil
}

// Save writes the settings (owner-only, like the rest of the state).
func (s Settings) Save(stateDir string) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := filepath.Join(stateDir, SettingsFile+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(stateDir, SettingsFile))
}

// Decision is what one close of the window should do.
type Decision string

const (
	LetClose    Decision = "close"   // quit
	Hide        Decision = "hide"    // keep running in the tray
	Ask         Decision = "ask"     // keep the window, ask tray-or-quit
	ConfirmQuit Decision = "confirm" // keep the window, ask before quitting with transfers running
)

// decide is the whole closing rule. Without a tray, closing quits whatever
// was chosen: a hidden window with no icon to bring it back strands the app.
func decide(close string, hasTray bool, running int) Decision {
	switch {
	case !hasTray && running > 0:
		return ConfirmQuit
	case !hasTray:
		return LetClose
	case close == CloseTray:
		return Hide
	case close == CloseQuit && running > 0:
		return ConfirmQuit
	case close == CloseQuit:
		return LetClose
	}
	return Ask
}

// tomorrow is when "until tomorrow" ends: 08:00 local on the next day.
func tomorrow(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d+1, 8, 0, 0, 0, now.Location())
}
