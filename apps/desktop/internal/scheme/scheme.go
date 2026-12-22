// Package scheme makes a downloaded copy of the app the current user's
// handler for halyard:// links. Installed packages (.deb, .rpm, and the
// like) register the scheme themselves, and macOS reads it from the app
// bundle; a Windows .exe or a Linux AppImage has nothing that does.
package scheme

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

// Name is the scheme.
const Name = "halyard"

// Register records this copy as the handler for the current user, unless
// it is a package's copy or the registration already points at it. Run it
// at every start: a copy that was moved registers its new path.
func Register() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	target, ok := downloaded(runtime.GOOS, exe, os.Getenv("APPIMAGE"))
	if !ok {
		return nil
	}
	return register(target)
}

// downloaded returns the file links should start: the AppImage on Linux,
// the .exe on Windows; false for anything a package manager installed (the
// same test the updater uses) and on other systems.
func downloaded(goos, exe, appImage string) (string, bool) {
	var target string
	switch goos {
	case "linux":
		target = appImage // a plain binary, or one a package installed
	case "windows":
		if strings.EqualFold(filepath.Ext(exe), ".exe") {
			target = exe
		}
	}
	if target == "" {
		return "", false
	}
	if managed, _ := update.PackageManaged(target); managed {
		return "", false
	}
	return target, true
}

// windowsCommand is the shell\open\command value: the link as the only
// argument.
func windowsCommand(exe string) string { return `"` + exe + `" "%1"` }

// desktopEntry is the Linux handler entry: hidden from menus (it only
// claims the scheme), starting appImage with the link.
func desktopEntry(appImage string) string {
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=Halyard\n" +
		"Comment=Opens halyard:// links in Halyard.\n" +
		"Exec=" + execQuote(appImage) + " %u\n" +
		"Icon=net.anorebel.halyard\n" +
		"Terminal=false\n" +
		"NoDisplay=true\n" +
		"MimeType=x-scheme-handler/" + Name + ";\n" +
		"StartupWMClass=net.anorebel.halyard\n"
}

// execQuote quotes a path for an Exec line (Desktop Entry Specification):
// inside double quotes, `"`, "`", "$" and "\" take a backslash; "%" is
// doubled (field codes); then the value's own escaping doubles every "\".
func execQuote(p string) string {
	var b strings.Builder
	for _, r := range p {
		switch r {
		case '"', '`', '$', '\\':
			b.WriteByte('\\')
		case '%':
			b.WriteByte('%')
		}
		b.WriteRune(r)
	}
	return `"` + strings.ReplaceAll(b.String(), `\`, `\\`) + `"`
}
