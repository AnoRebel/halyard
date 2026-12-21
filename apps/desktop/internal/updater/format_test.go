package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	wails "github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/endpoint"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

// The manifest core/pkg/update writes is the one Wails' endpoint provider
// reads: same artifact choice, digest and signature.
func TestWailsReadsOurManifest(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	build := []byte("halyard-desktop 1.2.0 linux/amd64")
	a, err := update.Sign(priv, bytes.NewReader(build))
	if err != nil {
		t.Fatal(err)
	}
	a.URL, a.Filename, a.Platform, a.Arch = "Halyard-x86_64.AppImage", "Halyard-x86_64.AppImage", "linux", "amd64"
	m := update.Manifest{SchemaVersion: update.SchemaVersion, Version: "1.2.0", Channel: "stable",
		Artifacts: []update.Artifact{{URL: "other", Platform: "darwin", DigestAlgo: "sha256", Digest: "AA==", SignatureAlgo: "ed25519", Signature: "AA=="}, a}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()

	p, err := endpoint.New(endpoint.Config{URL: srv.URL + "/stable/latest.json", Channel: "stable"})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := p.Check(context.Background(), wails.CheckRequest{CurrentVersion: "1.1.0", Platform: "linux", Arch: "amd64"})
	if err != nil || rel == nil {
		t.Fatalf("check: %v %v", rel, err)
	}
	v := rel.Verification
	if v == nil || v.DigestAlgo != "sha256" || v.SignatureAlgo != "ed25519" {
		t.Fatalf("verification: %+v", v)
	}
	sum := sha256.Sum256(build)
	if !bytes.Equal(v.Digest, sum[:]) || !ed25519.Verify(pub, v.Digest, v.Signature) {
		t.Fatal("Wails sees a different digest or signature")
	}
	if rel.Artifact.Filename != a.Filename || rel.Metadata["endpoint.artifact.url"] != srv.URL+"/stable/"+a.URL {
		t.Fatalf("artifact: %+v %v", rel.Artifact, rel.Metadata)
	}
	if rel, _ := p.Check(context.Background(), wails.CheckRequest{CurrentVersion: "1.2.0", Platform: "linux", Arch: "amd64"}); rel != nil {
		t.Fatal("offered the version already installed")
	}
}
