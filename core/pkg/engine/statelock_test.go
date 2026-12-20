package engine

import (
	"errors"
	"os"
	"testing"
)

// A second engine on the same state is refused and names the holder; after
// Close the state can be opened again.
func TestStateLock(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Config{StateDir: dir, FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(Config{StateDir: dir, FileKeyStore: true})
	var inUse *StateInUseError
	if !errors.As(err, &inUse) || inUse.PID != os.Getpid() {
		t.Fatalf("second engine: %v", err)
	}
	a.Close()
	a.Close() // twice is fine
	b, err := New(Config{StateDir: dir, FileKeyStore: true})
	if err != nil {
		t.Fatalf("after Close: %v", err)
	}
	b.Close()
}
