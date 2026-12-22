package scheme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The entry is written once per path, and again when the AppImage moved.
func TestWriteEntry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "applications")
	for i, c := range []struct {
		path    string
		changed bool
	}{{"/a/Halyard.AppImage", true}, {"/a/Halyard.AppImage", false}, {"/b/Halyard.AppImage", true}} {
		changed, err := writeEntry(dir, c.path)
		if err != nil || changed != c.changed {
			t.Fatalf("%d: changed %v, %v", i, changed, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, entryName))
	if !strings.Contains(string(b), "Exec=\"/b/Halyard.AppImage\" %u\n") || !strings.Contains(string(b), "MimeType=x-scheme-handler/halyard;\n") {
		t.Fatalf("entry:\n%s", b)
	}
}
