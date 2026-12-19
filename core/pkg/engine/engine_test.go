package engine

import (
	"path/filepath"
	"testing"
)

func TestNewRequiresStateDir(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected error for empty StateDir")
	}
}

func TestIndependentEngines(t *testing.T) {
	a, err := New(Config{StateDir: filepath.Join(t.TempDir(), "a")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(Config{StateDir: filepath.Join(t.TempDir(), "b")})
	if err != nil {
		t.Fatal(err)
	}
	if a.StateDir() == b.StateDir() {
		t.Fatal("engines share state")
	}
}
