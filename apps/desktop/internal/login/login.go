// Package login writes the item that opens Halyard at sign-in where Wails'
// own (application.AutostartManager) doesn't work for us:
//
//   - A Linux AppImage runs from a mount that is gone after a restart. Wails
//     registers that path; the item must start the AppImage itself.
//   - From macOS 13 Wails registers the app bundle, which can't be given
//     arguments, so Halyard couldn't tell a start at sign-in from any other.
//     A launch agent can.
//
// Everywhere else Item reports false, and Wails' is used.
package login

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/AnoRebel/halyard/apps/desktop/internal/scheme"
)

// Item is a login item: a file and what it holds.
type Item struct{ path, body string }

// For returns this copy's item, or false where Wails' works. id names the
// file; args are passed at sign-in.
func For(id string, args ...string) (Item, bool) {
	exe, err := os.Executable()
	if err != nil {
		return Item{}, false
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	home, _ := os.UserHomeDir()
	return item(runtime.GOOS, exe, home, os.Getenv, id, args)
}

func item(goos, exe, home string, env func(string) string, id string, args []string) (Item, bool) {
	switch appImage := env("APPIMAGE"); {
	case goos == "linux" && filepath.IsAbs(appImage):
		dir := env("XDG_CONFIG_HOME")
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(home, ".config")
		}
		run := []string{scheme.ExecQuote(appImage)}
		for _, a := range args {
			run = append(run, scheme.ExecQuote(a))
		}
		return Item{filepath.Join(dir, "autostart", id+".desktop"), "[Desktop Entry]\n" +
			"Type=Application\n" +
			"Name=Halyard\n" +
			"Exec=" + strings.Join(run, " ") + "\n" +
			"Icon=" + id + "\n" +
			"Terminal=false\n" +
			"X-GNOME-Autostart-enabled=true\n"}, true
	case goos == "darwin":
		var run bytes.Buffer
		for _, a := range append([]string{exe}, args...) {
			run.WriteString("    <string>")
			xml.EscapeText(&run, []byte(a))
			run.WriteString("</string>\n")
		}
		return Item{filepath.Join(home, "Library", "LaunchAgents", id+".plist"), xml.Header +
			`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n" +
			"<plist version=\"1.0\">\n<dict>\n" +
			"  <key>Label</key>\n  <string>" + id + "</string>\n" +
			"  <key>ProgramArguments</key>\n  <array>\n" + run.String() + "  </array>\n" +
			"  <key>RunAtLoad</key>\n  <true/>\n" +
			"  <key>ProcessType</key>\n  <string>Interactive</string>\n" +
			"</dict>\n</plist>\n"}, true
	}
	return Item{}, false
}

// Enabled reports whether the item is there.
func (i Item) Enabled() bool {
	_, err := os.Stat(i.path)
	return err == nil
}

// Enable writes the item, replacing one that starts another copy.
func (i Item) Enable() error {
	if have, err := os.ReadFile(i.path); err == nil && string(have) == i.body {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(i.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(i.path, []byte(i.body), 0o644)
}

// Disable removes the item.
func (i Item) Disable() error {
	if err := os.Remove(i.path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
