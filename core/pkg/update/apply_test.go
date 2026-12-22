package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, cur string
		want   bool
	}{
		{"1.2.0", "1.1.9", true}, {"v1.2.0", "1.2.0", false}, {"1.1.0", "1.2.0", false},
		{"1.2.0", "1.2.0-beta.3", true}, {"1.2.0-beta.2", "1.2.0-beta.10", false},
		{"0.1.0", "0.0.0-dev", true}, {"garbage", "1.0.0", false}, {"1.0.0", "", true},
	} {
		if got := Newer(c.a, c.cur); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.cur, got)
		}
	}
}

// release serves a manifest with one artifact for this platform.
func release(t *testing.T, priv ed25519.PrivateKey, build []byte, tamper bool) string {
	a, _ := Sign(priv, bytes.NewReader(build))
	a.URL, a.Platform, a.Arch = "bin/halyard", runtime.GOOS, runtime.GOARCH
	served := build
	if tamper {
		served = append(bytes.Clone(build[:len(build)-1]), build[len(build)-1]^1)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stable/latest.json":
			json.NewEncoder(w).Encode(Manifest{SchemaVersion: 1, Version: "1.1.0", Artifacts: []Artifact{a}})
		case "/stable/bin/halyard":
			w.Write(served)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/stable/latest.json"
}

func installed(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "halyard")
	if err := os.WriteFile(p, []byte("old build"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func fetchAndApply(t *testing.T, mURL string, pub ed25519.PublicKey, target string) error {
	m, err := Fetch(context.Background(), http.DefaultClient, mURL)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := m.Pick(runtime.GOOS, runtime.GOARCH)
	if !ok || !Newer(m.Version, "1.0.0") {
		t.Fatalf("no newer artifact: %+v", m)
	}
	return Apply(context.Background(), http.DefaultClient, mURL, a, pub, target)
}

func TestApply(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	target := installed(t)
	if err := fetchAndApply(t, release(t, priv, []byte("new build"), false), pub, target); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new build" {
		t.Fatalf("target holds %q", b)
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if entries, _ := os.ReadDir(filepath.Dir(target)); len(entries) != 1 {
		t.Fatalf("left files behind: %v", entries)
	}
}

func TestApplyRefuses(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	for name, c := range map[string]struct {
		url  string
		pub  ed25519.PublicKey
		want error
	}{
		"tampered artifact": {release(t, priv, []byte("new build"), true), pub, ErrTampered},
		"wrong key":         {release(t, priv, []byte("new build"), false), other, ErrSignature},
	} {
		target := installed(t)
		if err := fetchAndApply(t, c.url, c.pub, target); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if b, _ := os.ReadFile(target); string(b) != "old build" {
			t.Errorf("%s: target changed to %q", name, b)
		}
		if entries, _ := os.ReadDir(filepath.Dir(target)); len(entries) != 1 {
			t.Errorf("%s: left files behind: %v", name, entries)
		}
	}
	unsigned := Artifact{URL: "x", DigestAlgo: DigestAlgo, Digest: "AA=="}
	if err := Apply(context.Background(), http.DefaultClient, "http://127.0.0.1:1/m.json", unsigned, pub, installed(t)); !errors.Is(err, ErrUnsigned) {
		t.Errorf("unsigned: %v", err)
	}
	if _, err := Fetch(context.Background(), http.DefaultClient, release(t, priv, nil, false)+".missing"); err == nil {
		t.Error("a missing manifest was not an error")
	}
}

func TestSelfUpdatable(t *testing.T) {
	if ok, why := SelfUpdatable("/usr/bin/halyard"); ok || why == "" {
		t.Error("/usr/bin is package-managed")
	}
	dir := t.TempDir()
	if ok, why := SelfUpdatable(filepath.Join(dir, "halyard")); !ok {
		t.Errorf("temp dir: %s", why)
	}
	for _, p := range []string{"/nix/store/x-halyard/bin/halyard", "/var/lib/flatpak/app/x/halyard",
		`C:/Users/me/scoop/apps/halyard/current/halyard.exe`, `C:\Users\me\AppData\Local\Microsoft\WinGet\Packages\x\halyard.exe`} {
		if ok, _ := PackageManaged(p); !ok {
			t.Errorf("%s is package-managed", p)
		}
	}
	t.Setenv("HALYARD_NO_SELF_UPDATE", "1")
	if ok, _ := SelfUpdatable(filepath.Join(dir, "halyard")); ok {
		t.Error("opt-out ignored")
	}
}
