// Package updater is the desktop app's in-app updates, on the Wails updater
// with the release manifest from core/pkg/update.
package updater

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

// CanSelfUpdate reports whether the running copy can replace itself in
// place, and when it can't, why. Copies that can't (a distribution's
// package, a plain Linux binary, a read-only location) are still told about
// updates and pointed at the release page.
func CanSelfUpdate() (bool, string) {
	exe, err := os.Executable()
	if err != nil {
		return false, "cannot locate the running executable"
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return Eligibility(runtime.GOOS, exe, os.Getenv("APPIMAGE"))
}

// Eligibility is CanSelfUpdate with its inputs passed in: the OS, the
// executable path and $APPIMAGE. The update is staged beside the file it
// replaces and renamed into place, so on every platform the question is
// whether that directory is writable.
func Eligibility(goos, exe, appImage string) (bool, string) {
	var target string
	switch goos {
	case "linux":
		if appImage == "" {
			return false, "not running from an AppImage"
		}
		target = appImage
	case "darwin":
		bundle, ok := appBundle(exe)
		if !ok {
			return false, "not running from an .app bundle"
		}
		target = bundle
	case "windows":
		if !strings.EqualFold(filepath.Ext(exe), ".exe") {
			return false, "not running from an .exe"
		}
		target = exe
	default:
		return false, "in-app updates are not supported on " + goos
	}
	if managed, why := update.PackageManaged(target); managed {
		return false, why
	}
	dir := filepath.Dir(target)
	if !writable(dir) {
		return false, "the install location is not writable: " + dir
	}
	return true, ""
}

// appBundle returns the outermost .app directory exe lives in.
func appBundle(exe string) (string, bool) {
	clean := filepath.Clean(exe)
	i := strings.Index(clean, ".app"+string(filepath.Separator))
	if i < 0 {
		return "", false
	}
	return clean[:i+len(".app")], true
}

// writable probes dir as the updater will use it, by creating and removing a
// file: permission bits alone miss ACLs, read-only mounts and sandboxes.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".halyard-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}
