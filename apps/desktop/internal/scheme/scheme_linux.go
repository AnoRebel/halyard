package scheme

import (
	"os"
	"os/exec"
	"path/filepath"
)

// entryName is the handler's file in ~/.local/share/applications. It is not
// the packages' net.anorebel.halyard.desktop, which it would shadow.
const entryName = "net.anorebel.halyard-appimage.desktop"

func register(appImage string) error {
	dir, err := applicationsDir()
	if err != nil {
		return err
	}
	changed, err := writeEntry(dir, appImage)
	if err != nil || !changed {
		return err
	}
	if _, err := exec.LookPath("update-desktop-database"); err == nil {
		exec.Command("update-desktop-database", dir).Run() // a cache; desktops rescan without it
	}
	if _, err := exec.LookPath("xdg-mime"); err == nil {
		return exec.Command("xdg-mime", "default", entryName, "x-scheme-handler/"+Name).Run()
	}
	return nil
}

// applicationsDir is $XDG_DATA_HOME/applications, ~/.local/share/applications by default.
func applicationsDir() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "applications"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "applications"), nil
}

// writeEntry writes the entry for appImage into dir unless it is already
// there as is; changed says whether it wrote.
func writeEntry(dir, appImage string) (changed bool, err error) {
	path := filepath.Join(dir, entryName)
	want := desktopEntry(appImage)
	if have, err := os.ReadFile(path); err == nil && string(have) == want {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, []byte(want), 0o644)
}
