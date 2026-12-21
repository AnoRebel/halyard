package remotefs

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestContainment(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	os.MkdirAll(filepath.Join(root, "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "sub", "a.txt"), []byte("inside"), 0o644)
	os.WriteFile(filepath.Join(base, "secret"), []byte("outside"), 0o600)
	os.Symlink(filepath.Join(base, "secret"), filepath.Join(root, "out-file"))
	os.Symlink(base, filepath.Join(root, "out-dir"))
	os.Symlink("../../secret", filepath.Join(root, "sub", "rel-out"))
	os.Symlink("a.txt", filepath.Join(root, "sub", "in-link"))
	os.WriteFile(filepath.Join(root, ".halyard-x.part"), []byte("partial"), 0o600)

	d, err := OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	denied := []string{
		"../secret", "sub/../../secret", "..", "/etc/passwd", filepath.Join(base, "secret"),
		"out-file", "out-dir", "out-dir/secret", "sub/rel-out", `sub\..\..\secret`, "C:/x", "a\x00b",
	}
	for _, n := range denied {
		if _, err := d.Stat(n); !errors.Is(err, ErrDenied) {
			t.Errorf("Stat(%q) = %v, want denied", n, err)
		}
		if f, _, err := d.Open(n); err == nil {
			b, _ := io.ReadAll(f)
			t.Errorf("Open(%q) read %q", n, b)
		}
		if _, err := d.List(n); err == nil {
			t.Errorf("List(%q) succeeded", n)
		}
	}
	// Writing onto an escaping link's name is allowed: the part file sits in
	// the root, and the commit replaces the link itself, not its target.
	for _, n := range denied[:5] {
		if _, _, err := d.Part(n, "h"); err == nil {
			t.Errorf("Part(%q) succeeded", n)
		}
	}

	// Inside the root everything works, an in-root symlink included.
	if e, err := d.Stat("sub/in-link"); err != nil || e.Size != 6 {
		t.Errorf("in-root link: %v %v", e, err)
	}
	if _, err := d.Stat("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	es, err := d.List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0].Name != "sub" || es[0].Type != "dir" {
		t.Errorf("root listing %+v (escaping links and part files must be hidden)", es)
	}
	es, _ = d.List("sub")
	if len(es) != 2 || es[0].Name != "a.txt" || es[1].Name != "in-link" {
		t.Errorf("sub listing %+v", es)
	}

	// Write through a part file, then commit.
	f, part, err := d.Part("new/b.txt", "abc")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("hello")
	f.Close()
	if _, err := os.Stat(filepath.Join(root, "new", "b.txt")); !os.IsNotExist(err) {
		t.Error("target visible before commit")
	}
	if err := d.Commit(part, "new/b.txt", 0o640, 0); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "new", "b.txt")); string(b) != "hello" {
		t.Errorf("committed %q", b)
	}
	if err := d.Commit(part, "sub", 0, 0); err == nil {
		t.Error("committed over a folder")
	}
	f, part, _ = d.Part("out-file", "x")
	f.WriteString("replaced")
	f.Close()
	if err := d.Commit(part, "out-file", 0, 0); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(base, "secret")); string(b) != "outside" {
		t.Errorf("outside file changed to %q", b)
	}
	// A symlinked folder swapped in can't redirect a write outside.
	os.RemoveAll(filepath.Join(root, "new"))
	os.Symlink(base, filepath.Join(root, "new"))
	if _, _, err := d.Part("new/c.txt", "h"); err == nil {
		t.Error("write through an escaping folder link")
	}
	if _, err := os.Stat(filepath.Join(base, TempPrefix+"h.part")); !os.IsNotExist(err) {
		t.Error("part file created outside the root")
	}
}
