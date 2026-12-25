package scheme

import "testing"

func TestDownloaded(t *testing.T) {
	for _, c := range []struct {
		goos, exe, appImage, want string
	}{
		{"linux", "/tmp/.mount_Halyard/halyard-desktop", "/home/u/Apps/Halyard.AppImage", "/home/u/Apps/Halyard.AppImage"},
		{"linux", "/home/u/bin/halyard-desktop", "", ""}, // a plain binary
		{"linux", "/usr/bin/halyard-desktop", "", ""},    // the .deb or .rpm
		{"linux", "/x", "/nix/store/abc-halyard/Halyard.AppImage", ""},
		{"windows", `C:\Users\u\Downloads\halyard-desktop.exe`, "", `C:\Users\u\Downloads\halyard-desktop.exe`},
		{"windows", `C:\Users\u\scoop\apps\halyard\halyard-desktop.exe`, "", ""},
		{"darwin", "/Applications/Halyard.app/Contents/MacOS/halyard-desktop", "", ""},
	} {
		got, ok := downloaded(c.goos, c.exe, c.appImage)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s %s %s: %q %v, want %q", c.goos, c.exe, c.appImage, got, ok, c.want)
		}
	}
}

func TestCommands(t *testing.T) {
	if got := windowsCommand(`C:\Program Files\Halyard\halyard-desktop.exe`); got != `"C:\Program Files\Halyard\halyard-desktop.exe" "%1"` {
		t.Errorf("windows: %s", got)
	}
	for in, want := range map[string]string{
		"/home/u/Apps/Halyard.AppImage":         `"/home/u/Apps/Halyard.AppImage"`,
		"/home/u/My Apps/Hal$ard 100%.AppImage": `"/home/u/My Apps/Hal\\$ard 100%%.AppImage"`,
		`/home/u/a"b\c`:                         `"/home/u/a\\"b\\\\c"`,
	} {
		if got := ExecQuote(in); got != want {
			t.Errorf("exec %q: %s, want %s", in, got, want)
		}
	}
}
