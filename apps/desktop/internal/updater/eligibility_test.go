package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEligibility(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	open := t.TempDir()
	locked := t.TempDir()
	os.Chmod(locked, 0o555)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	join := filepath.Join

	for _, c := range []struct {
		name, goos, exe, appImage string
		ok                        bool
		why                       string
	}{
		{"AppImage", "linux", "/tmp/.mount_x/usr/bin/halyard-desktop", join(open, "Halyard.AppImage"), true, ""},
		{"AppImage, read-only folder", "linux", "/tmp/.mount_x/usr/bin/halyard-desktop", join(locked, "Halyard.AppImage"), false, "not writable"},
		{"Linux package", "linux", "/usr/bin/halyard-desktop", "", false, "not running from an AppImage"},
		{"macOS bundle", "darwin", join(open, "Halyard.app", "Contents", "MacOS", "Halyard"), "", true, ""},
		{"macOS bundle, read-only folder", "darwin", join(locked, "Halyard.app", "Contents", "MacOS", "Halyard"), "", false, "not writable"},
		{"macOS bare binary", "darwin", join(open, "halyard-desktop"), "", false, "not running from an .app bundle"},
		{"Windows exe", "windows", join(open, "Halyard.exe"), "", true, ""},
		{"Windows exe, read-only folder", "windows", join(locked, "Halyard.exe"), "", false, "not writable"},
		{"Windows, no .exe", "windows", join(open, "Halyard"), "", false, "not running from an .exe"},
		{"other OS", "freebsd", join(open, "halyard-desktop"), "", false, "not supported on freebsd"},
	} {
		ok, why := Eligibility(c.goos, c.exe, c.appImage)
		if ok != c.ok || !strings.Contains(why, c.why) {
			t.Errorf("%s: got %v %q", c.name, ok, why)
		}
	}
	if entries, _ := os.ReadDir(open); len(entries) != 0 {
		t.Errorf("the probe left files behind: %v", entries)
	}
}
