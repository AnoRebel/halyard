package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

func TestKeygenAndManifest(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "release.key")
	var out bytes.Buffer
	if err := run([]string{"keygen", "-out", key}, &out); err != nil {
		t.Fatal(err)
	}
	pub, err := update.ParsePublicKey(out.String())
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(key); fi.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v", fi.Mode())
	}
	if strings.Contains(out.String(), "PRIVATE") {
		t.Fatal("printed the private key")
	}
	if err := run([]string{"keygen", "-out", key}, &out); err == nil {
		t.Fatal("overwrote an existing key")
	}

	lin, win := filepath.Join(dir, "halyard_linux_amd64"), filepath.Join(dir, "halyard_windows_amd64.exe")
	os.WriteFile(lin, []byte("linux build"), 0o644)
	os.WriteFile(win, []byte("windows build"), 0o644)
	manifest := filepath.Join(dir, "out", "stable", "latest.json")
	if err := run([]string{"manifest", "-product", "halyard", "-key", key, "-version", "1.2.0", "-out", manifest, "linux/amd64=" + lin, "windows/amd64=" + win}, nil); err != nil {
		t.Fatal(err)
	}
	var m update.Manifest
	b, _ := os.ReadFile(manifest)
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.SchemaVersion != 1 || m.Version != "1.2.0" || m.Channel != "stable" || len(m.Artifacts) != 2 {
		t.Fatalf("manifest: %s", b)
	}
	a, ok := m.Pick("windows", "amd64")
	if !ok || a.URL != "halyard_windows_amd64.exe" {
		t.Fatalf("pick: %+v", a)
	}
	f, _ := os.Open(win)
	defer f.Close()
	if err := update.Verify(pub, a, f); err != nil {
		t.Fatal(err)
	}
	if err := m.VerifyRelease(pub, update.CLI, "stable", "windows/amd64", a); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"manifest", "-key", key, "-version", "1.2.0", "-out", manifest, "linux/amd64=" + lin}, nil); err == nil {
		t.Fatal("signed files without saying which app they are")
	}

	// The key also comes from the environment (CI), and a channel is checked.
	pemText, _ := os.ReadFile(key)
	t.Setenv("HALYARD_RELEASE_KEY", string(pemText))
	log := filepath.Join(dir, "changelog.json")
	os.WriteFile(log, []byte(`{"versions":[]}`), 0o644)
	if err := run([]string{"manifest", "-product", "halyard", "-version", "1.2.1", "-critical", "-changelog", log, "-out", manifest, "linux/amd64=" + lin}, nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(manifest)
	var crit update.Manifest
	if json.Unmarshal(b, &crit); crit.Metadata["critical"] != true {
		t.Fatalf("-critical: %s", b)
	}
	if ca, ok := crit.ChangelogArtifact(); !ok || ca.URL != "changelog.json" || update.Verify(pub, ca, strings.NewReader(`{"versions":[]}`)) != nil {
		t.Fatalf("-changelog: %s", b)
	}
	// Published elsewhere than the manifest: every URL, the changelog's too, is
	// under the prefix.
	pre := "https://example.org/releases/download/v1.2.1/"
	if err := run([]string{"manifest", "-product", "halyard", "-version", "1.2.1", "-changelog", log, "-url-prefix", pre, "-out", manifest, "linux/amd64=" + lin}, nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(manifest)
	var abs update.Manifest
	json.Unmarshal(b, &abs)
	if ca, _ := abs.ChangelogArtifact(); abs.Artifacts[0].URL != pre+"halyard_linux_amd64" || ca.URL != pre+"changelog.json" {
		t.Fatalf("-url-prefix: %s", b)
	}
	if err := run([]string{"manifest", "-product", "halyard", "-version", "1", "-channel", "nightly", "-out", manifest, "linux/amd64=" + lin}, nil); err == nil {
		t.Fatal("unknown channel accepted")
	}
}

func TestPrepare(t *testing.T) {
	p := filepath.Join(t.TempDir(), "CHANGELOG.md")
	os.WriteFile(p, []byte("# Changelog\n\n## [Unreleased]\n\n### Fixed\n\n- f\n\n## [0.1.0] - 2026-01-01\n\n### Added\n\n- a\n"), 0o644)
	var out bytes.Buffer
	if err := run([]string{"prepare", "-changelog", p, "-date", "2026-12-22"}, &out); err != nil || out.String() != "0.1.1\n" {
		t.Fatalf("prepare: %q %v", out.String(), err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "## [Unreleased]\n\n## [0.1.1] - 2026-12-22\n\n### Fixed") {
		t.Fatalf("changelog:\n%s", b)
	}
	// Nothing new to release, and an older -version, are refused.
	if run([]string{"prepare", "-changelog", p}, &out) == nil {
		t.Fatal("released an empty Unreleased")
	}
	os.WriteFile(p, []byte("# Changelog\n\n## [Unreleased]\n\n### Fixed\n\n- f\n\n## [0.1.0] - 2026-01-01\n"), 0o644)
	if run([]string{"prepare", "-changelog", p, "-version", "0.1.0"}, &out) == nil {
		t.Fatal("accepted a version that isn't newer")
	}
}
