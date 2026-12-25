// Package filemenu puts "Send with Halyard" in the file manager's right-click
// menu, for the current user only. macOS isn't here: Finder's Open With lists
// the app from its Info.plist.
package filemenu

import (
	"os"
	"path/filepath"
	"runtime"
)

// Name is what the menus say.
const Name = "Send with Halyard"

// target is the file to start: the AppImage on Linux when it is one, whose
// own mount is gone once it ends; this program otherwise.
func target() (string, error) {
	if a := os.Getenv("APPIMAGE"); a != "" && runtime.GOOS == "linux" {
		return a, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}

// Set adds or removes the entries. Adding again points them at this copy.
func Set(on bool) error {
	if !on {
		return remove()
	}
	exe, err := target()
	if err != nil {
		return err
	}
	return add(exe)
}
