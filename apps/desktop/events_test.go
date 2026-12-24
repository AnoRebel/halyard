package main

import (
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/apps/desktop/internal/shell"
)

// Every event the Go side sends must have a listener in the window: one
// without does nothing when the user picks its tray item or notification.
func TestWindowListensForEveryEvent(t *testing.T) {
	var src strings.Builder
	err := fs.WalkDir(os.DirFS("frontend/app"), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".vue") || strings.HasSuffix(p, ".ts")) {
			return err
		}
		b, err := os.ReadFile("frontend/app/" + p)
		src.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		eventLink, eventShared, eventFilesDropped, eventChangelog,
		shell.EventAskClose, shell.EventConfirmQuit, shell.EventNavigate, shell.EventOpenSession,
		shell.EventVisibility, shell.EventUpdates, shell.EventAbout,
	} {
		if !strings.Contains(src.String(), `Events.On("`+name+`"`) {
			t.Errorf("nothing in the window listens for %q", name)
		}
	}
	// Themes are followed through a helper that takes the event's name.
	if b, _ := os.ReadFile("frontend/app/utils/theme-sync.ts"); !strings.Contains(string(b), eventThemes) {
		t.Errorf("theme sync does not follow %q", eventThemes)
	}
}
