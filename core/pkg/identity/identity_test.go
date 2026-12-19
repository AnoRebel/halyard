package identity

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestKeychainIdentityStable(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	a, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Created || a.Backend != BackendKeychain || a.Warning != "" {
		t.Fatalf("first run: %+v", a)
	}
	b, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b.Created || b.Identity.ID() != a.Identity.ID() {
		t.Fatalf("identity changed: %s vs %s", a.Identity.ID(), b.Identity.ID())
	}
	if _, err := os.Stat(filepath.Join(dir, keyFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("key file written although keychain worked")
	}
}

func TestFileFallback(t *testing.T) {
	keyring.MockInitWithError(errors.New("no keychain"))
	dir := t.TempDir()
	a, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.Backend != BackendFile || a.Warning == "" {
		t.Fatalf("expected file fallback with warning: %+v", a)
	}
	if strings.Contains(a.Warning, string(a.Identity.Seed())) {
		t.Fatal("warning leaks key")
	}
	fi, err := os.Stat(filepath.Join(dir, keyFile))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v, want 0600", fi.Mode().Perm())
	}
	b, err := LoadOrCreate(dir)
	if err != nil || b.Identity.ID() != a.Identity.ID() {
		t.Fatalf("reload: %v %s", err, b.Identity.ID())
	}
}

func TestKeychainLaterUnavailableIsAnError(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	if _, err := LoadOrCreate(dir); err != nil {
		t.Fatal(err)
	}
	keyring.MockInitWithError(errors.New("locked"))
	if _, err := LoadOrCreate(dir); err == nil {
		t.Fatal("expected error, not a new identity")
	}
}

func TestIDAndDisplay(t *testing.T) {
	id := FromSeed(make([]byte, 32))
	if len(id.ID()) != 32 || id.String() != id.ID() {
		t.Fatalf("bad id %q", id.ID())
	}
	d := Display(id.ID())
	if strings.Count(d, "-") != 7 || strings.ReplaceAll(d, "-", "") != id.ID() {
		t.Fatalf("bad display %q", d)
	}
}
func TestTwoStateDirsKeepSeparateKeychainKeys(t *testing.T) {
	keyring.MockInit()
	a, b := t.TempDir(), t.TempDir()
	la, err := LoadOrCreate(a)
	if err != nil {
		t.Fatal(err)
	}
	lb, err := LoadOrCreate(b)
	if err != nil {
		t.Fatal(err)
	}
	ra, _ := LoadOrCreate(a)
	rb, _ := LoadOrCreate(b)
	if la.Identity.ID() == lb.Identity.ID() || ra.Identity.ID() != la.Identity.ID() || rb.Identity.ID() != lb.Identity.ID() {
		t.Fatal("state dirs overwrote each other's keychain entry")
	}
}

func TestFileOnlyNeverTouchesKeychain(t *testing.T) {
	keyring.MockInitWithError(errors.New("must not be called"))
	dir := t.TempDir()
	l, err := LoadOrCreateFile(dir)
	if err != nil || l.Backend != BackendFile || l.Warning != "" {
		t.Fatal(l, err)
	}
	again, err := LoadOrCreate(dir) // marker says file
	if err != nil || again.Identity.ID() != l.Identity.ID() {
		t.Fatal(err)
	}
}
