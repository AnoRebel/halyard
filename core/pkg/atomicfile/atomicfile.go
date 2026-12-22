// Package atomicfile replaces small state files so that a crash or power
// loss leaves either the old contents or the new, never a torn or empty
// file.
package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
)

// Write replaces name with b (mode 0600): it writes a temporary file next
// to it, syncs it, renames it over name, then syncs the folder (Unix) so
// the rename itself survives a crash.
func Write(name string, b []byte) error {
	tmp := name + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		return err
	}
	if runtime.GOOS == "windows" { // folders can't be opened for syncing there
		return nil
	}
	d, err := os.Open(filepath.Dir(name))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
