package login

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestItem(t *testing.T) {
	none := func(string) string { return "" }
	for goos, exe := range map[string]string{"linux": "/usr/bin/halyard-desktop", "windows": `C:\Halyard.exe`} {
		if _, ok := item(goos, exe, "/h", none, "id", nil); ok {
			t.Errorf("%s: Wails' item works there", goos)
		}
	}

	// An AppImage: the file itself, never the mount it runs from.
	env := func(k string) string { return map[string]string{"APPIMAGE": "/h/My Apps/Halyard.AppImage"}[k] }
	i, ok := item("linux", "/tmp/.mount_HalyarX1/usr/bin/halyard-desktop", "/h", env, "net.x", []string{"--at-login"})
	if !ok || i.path != "/h/.config/autostart/net.x.desktop" || !strings.Contains(i.body, "\nExec=\"/h/My Apps/Halyard.AppImage\" \"--at-login\"\n") || strings.Contains(i.body, ".mount_") {
		t.Fatalf("%v %+v", ok, i)
	}

	i, ok = item("darwin", "/Applications/A & B.app/Contents/MacOS/halyard", "/Users/u", none, "net.x", []string{"--at-login"})
	if !ok || i.path != "/Users/u/Library/LaunchAgents/net.x.plist" || !strings.Contains(i.body, "<string>/Applications/A &amp; B.app/Contents/MacOS/halyard</string>\n    <string>--at-login</string>") {
		t.Fatalf("%v %+v", ok, i)
	}
}

func TestEnableDisable(t *testing.T) {
	i := Item{filepath.Join(t.TempDir(), "autostart", "x.desktop"), "new"}
	if i.Enabled() || i.Disable() != nil {
		t.Fatal("nothing there yet")
	}
	for range 2 {
		if err := i.Enable(); err != nil || !i.Enabled() {
			t.Fatal(err)
		}
	}
	os.WriteFile(i.path, []byte("moved copy"), 0o644)
	if err := i.Enable(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(i.path); string(b) != "new" {
		t.Fatalf("%q", b)
	}
	if err := i.Disable(); err != nil || i.Enabled() {
		t.Fatal(err)
	}
}
