package quick

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a b.txt"), filepath.Join(dir, "-b")
	for _, f := range []string{a, b} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		args []string
		want []string
		ok   bool
	}{
		{[]string{"halyard-desktop"}, nil, false},
		{[]string{"halyard-desktop", a}, nil, false},
		{[]string{"halyard-desktop", SendArg}, nil, true}, // the window, empty
		{[]string{"halyard-desktop", SendArg, "a b.txt", b, "gone"}, []string{a, b}, true},
	} {
		if got, ok := Files(c.args, dir); ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("Files(%q) = %q, %v; want %q, %v", c.args, got, ok, c.want, c.ok)
		}
	}
}

func TestTakeOnce(t *testing.T) {
	s := &Service{files: []string{"a"}}
	if got := s.Take(); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("Take = %q", got)
	}
	if got := s.Take(); len(got) != 0 {
		t.Fatalf("second Take = %q", got)
	}
}
