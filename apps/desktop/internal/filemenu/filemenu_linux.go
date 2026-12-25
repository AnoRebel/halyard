package filemenu

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/AnoRebel/halyard/apps/desktop/internal/quick"
	"github.com/AnoRebel/halyard/apps/desktop/internal/scheme"
)

// Offered is whether this system's menus can be changed here.
const Offered = true

const id = "net.anorebel.halyard-send"

type entry struct {
	path string // under the user's data directory
	mode os.FileMode
	text string
}

// entries are written whether or not the file manager is installed: it may
// be later, and the others ignore them.
func entries(exe string) []entry {
	run := scheme.ExecQuote(exe) + " " + quick.SendArg + " %F\n"
	return []entry{
		// Dolphin runs a user's own service menu only when it is executable.
		{"kio/servicemenus/" + id + ".desktop", 0o755, "[Desktop Entry]\nType=Service\nMimeType=application/octet-stream;inode/directory;\nActions=send\n\n" +
			"[Desktop Action send]\nName=" + Name + "\nIcon=net.anorebel.halyard\nExec=" + run},
		{"nemo/actions/" + id + ".nemo_action", 0o644, "[Nemo Action]\nName=" + Name + "\nIcon-Name=net.anorebel.halyard\nSelection=notnone\nExtensions=any;\nExec=" + run},
		// Thunar lists it under Send To.
		{"Thunar/sendto/" + id + ".desktop", 0o644, "[Desktop Entry]\nType=Application\nVersion=1.0\nName=Halyard\nIcon=net.anorebel.halyard\nExec=" + run},
		// Files (Nautilus) lists it under Scripts; a top-level item needs an
		// extension that isn't installed with it.
		{"nautilus/scripts/" + Name, 0o755, "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", `'\''`) + "' " + quick.SendArg + " \"$@\"\n"},
	}
}

func dataDir() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share"), err
}

// On is whether the entries are there.
func On() bool {
	dir, err := dataDir()
	if err != nil {
		return false
	}
	for _, e := range entries("") {
		if _, err := os.Stat(filepath.Join(dir, e.path)); err == nil {
			return true
		}
	}
	return false
}

func add(exe string) error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	for _, e := range entries(exe) {
		p := filepath.Join(dir, e.path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(e.text), e.mode); err != nil {
			return err
		}
	}
	return nil
}

func remove() error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries("") {
		if err := os.Remove(filepath.Join(dir, e.path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
