package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// signedManifest is what a client decodes from a published manifest.
func signedManifest(t *testing.T, priv ed25519.PrivateKey, product, version, channel string) *Manifest {
	t.Helper()
	m := &Manifest{SchemaVersion: 1, Version: version, Channel: channel}
	for _, target := range []string{"linux/amd64", "windows/amd64"} {
		a, err := Sign(priv, strings.NewReader(product+" "+version+" for "+target))
		if err != nil {
			t.Fatal(err)
		}
		a.Platform, a.Arch, _ = strings.Cut(target, "/")
		m.Artifacts = append(m.Artifacts, a)
	}
	log, _ := Sign(priv, bytes.NewReader([]byte("changes of "+version)))
	log.URL = "changelog.json"
	m.Metadata = map[string]any{"changelog": log}
	if err := m.SignRelease(priv, product); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(m)
	var out Manifest
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

// Every file in these manifests is really signed by the release key; what is
// wrong is what the manifest says it is.
func TestVerifyRelease(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	check := func(m *Manifest) error {
		a, ok := m.Pick("linux", "amd64")
		if !ok {
			t.Fatal("no artifact")
		}
		return m.VerifyRelease(pub, CLI, "stable", "linux/amd64", a)
	}
	good := func() *Manifest { return signedManifest(t, priv, CLI, "1.2.0", "stable") }
	if err := check(good()); err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]*Manifest{
		"an old file as a newer version": func() *Manifest { m := good(); m.Version = "9.0.0"; return m }(),
		"another channel's release":      signedManifest(t, priv, CLI, "1.2.0", "beta"),
		"another app's release":          signedManifest(t, priv, Desktop, "1.2.0", "stable"),
		"another key":                    signedManifest(t, other, CLI, "1.2.0", "stable"),
		"no release signatures":          func() *Manifest { m := good(); delete(m.Metadata, "releaseSignatures"); return m }(),
		"another system's file": func() *Manifest {
			m := good()
			m.Artifacts[0], m.Artifacts[1] = m.Artifacts[1], m.Artifacts[0]
			m.Artifacts[0].Platform, m.Artifacts[1].Platform = "linux", "windows"
			return m
		}(),
		"the changelog as a program": func() *Manifest {
			m := good()
			log, _ := m.ChangelogArtifact()
			log.Platform, log.Arch = "linux", "amd64"
			m.Artifacts = []Artifact{log}
			sigs := m.Metadata["releaseSignatures"].(map[string]any)
			sigs["linux/amd64"] = sigs["changelog"]
			return m
		}(),
	} {
		if err := check(m); !errors.Is(err, ErrRelease) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A file for any system can't be tied to one.
	if err := (&Manifest{Version: "1.0.0", Channel: "stable", Artifacts: []Artifact{{Digest: "AA=="}}}).SignRelease(priv, CLI); err == nil {
		t.Error("signed an artifact with no platform")
	}
}
