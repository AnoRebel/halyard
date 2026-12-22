package main

import "testing"

// A link that starts the app is read from its arguments on Linux and
// Windows, in any form links.Parse takes; macOS sends an event instead.
func TestLaunchLink(t *testing.T) {
	for _, c := range []struct {
		goos string
		args []string
		want string
	}{
		{"linux", []string{"/opt/Halyard.AppImage", "halyard://pair?t=x"}, "halyard://pair?t=x"},
		{"windows", []string{`C:\Halyard\halyard-desktop.exe`, "halyard:pair?t=x"}, "halyard:pair?t=x"},
		{"linux", []string{"halyard-desktop", "--hidden", "HALYARD://drop?u=x"}, "HALYARD://drop?u=x"},
		{"linux", []string{"halyard-desktop"}, ""},
		{"darwin", []string{"halyard-desktop", "halyard://pair?t=x"}, ""},
	} {
		if got, _ := launchLink(c.goos, c.args); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.goos, c.args, got, c.want)
		}
	}
}
