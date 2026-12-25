package filemenu

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSet(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	app := filepath.Join(dir, "My $Apps", "Hal'yard.AppImage")
	t.Setenv("APPIMAGE", app)
	os.MkdirAll(filepath.Dir(app), 0o755)
	os.WriteFile(app, []byte("#!/bin/sh\nprintf '%s|' \"$@\"\n"), 0o755)
	if On() {
		t.Fatal("on before it was set")
	}
	for range 2 { // again: the program was moved
		if err := Set(true); err != nil || !On() {
			t.Fatalf("Set(true): %v, on %v", err, On())
		}
	}
	// The Nautilus script passes odd names on as they are.
	out, err := exec.Command(filepath.Join(dir, "nautilus/scripts", Name), "/a b", `/c"d`).Output()
	if err != nil || string(out) != `--send|/a b|/c"d|` {
		t.Errorf("script: %q, %v", out, err)
	}
	if v, err := exec.LookPath("desktop-file-validate"); err == nil {
		if out, err := exec.Command(v, filepath.Join(dir, "Thunar/sendto", id+".desktop")).CombinedOutput(); err != nil {
			t.Errorf("%s", out)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "nemo/actions", id+".nemo_action")); !strings.Contains(string(b), `Exec="`) || !strings.Contains(string(b), `" --send %F`) {
		t.Errorf("nemo:\n%s", b)
	}
	if err := Set(false); err != nil || On() {
		t.Fatalf("Set(false): %v, on %v", err, On())
	}
	if err := Set(false); err != nil {
		t.Fatalf("again: %v", err)
	}
}
