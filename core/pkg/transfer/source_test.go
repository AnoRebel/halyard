package transfer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/manifest"
)

// A content:// source is read through the opener, by position (its opens
// share one offset), and sent under the name it carries.
func TestContentSource(t *testing.T) {
	data := bytes.Repeat([]byte("halyard "), 50_000)
	p := filepath.Join(t.TempDir(), "blob")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var asked []string
	open := Opener(func(uri string) (*os.File, error) {
		asked = append(asked, uri)
		f, err := os.Open(p)
		if err == nil {
			_, err = f.Seek(12_345, 0) // where an earlier reader left it
		}
		return f, err
	})
	const src = "content://media/external/42#My%20photo%231.jpg"
	m, sources, skipped, err := Prepare([]string{src}, Options{Recipients: []manifest.Party{{ID: "r", Key: make([]byte, 32)}}, Open: open})
	if err != nil || len(skipped) != 0 {
		t.Fatal(err, skipped)
	}
	if len(m.Files) != 1 || m.Files[0].Path != "My photo#1.jpg" || m.TotalSize != int64(len(data)) {
		t.Fatalf("manifest %+v, %d bytes", m.Files, m.TotalSize)
	}
	s := &Sender{Manifest: m, Sources: sources, Open: open}
	var got []byte
	for i := range m.Chunks {
		b, err := s.readChunk(i)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b...)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("chunks differ from the source")
	}
	for _, a := range asked {
		if a != "content://media/external/42" {
			t.Fatalf("opener asked for %q", a)
		}
	}
	if n, err := open.Size([]string{src}); err != nil || n != int64(len(data)) {
		t.Fatal(n, err)
	}
	// Without an opener (or once access is gone) it fails, not sends nothing.
	if _, _, _, err := Prepare([]string{src}, Options{Recipients: []manifest.Party{{ID: "r", Key: make([]byte, 32)}}}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no opener: %v", err)
	}
}

func TestSourceName(t *testing.T) {
	for in, want := range map[string]string{
		"/home/u/report.pdf":              "report.pdf",
		"content://p/7#a%2F..%2Fb.txt":    "a_.._b.txt",
		"content://p/7#..":                "file",
		"content://p/7":                   "7",
		"content://p/7#%E2%9B%B5.txt":     "⛵.txt",
		"content://p/doc%3A9#100%25.html": "100%.html",
	} {
		if got := SourceName(in); got != want {
			t.Errorf("SourceName(%q) = %q, want %q", in, got, want)
		}
	}
}
