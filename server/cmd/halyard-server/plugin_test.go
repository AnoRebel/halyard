package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/plugin"
)

func TestPluginCommand(t *testing.T) {
	pkg := t.TempDir()
	wasm := filepath.Join(pkg, "plugin.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", wasm, "../../internal/hub/testdata/plugin")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	code, _ := os.ReadFile(wasm)
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256(code)
	raw, _ := json.Marshal(plugin.Manifest{Name: "gate", Version: "1.0.0", ABI: plugin.ABI,
		Publisher: base64.StdEncoding.EncodeToString(pub), SHA256: hex.EncodeToString(sum[:]),
		Capabilities: []string{"auth:check"}})
	sig, _ := plugin.SignManifest(key, raw)
	os.WriteFile(filepath.Join(pkg, "plugin.json"), raw, 0o644)
	os.WriteFile(filepath.Join(pkg, "plugin.json.sig"), []byte(sig), 0o644)

	data := t.TempDir()
	env := func(string) string { return "" }
	do := func(args ...string) (string, int) {
		var out, errb bytes.Buffer
		c := run(append([]string{"plugin", "-data_dir", data}, args...), env, &out, &errb)
		return out.String() + errb.String(), c
	}
	if out, c := do("install", pkg); c != 0 || !strings.Contains(out, "waiting for approval") || !strings.Contains(out, "auth:check") {
		t.Fatalf("install: %d %s", c, out)
	}
	if out, c := do("enable", "gate"); c == 0 {
		t.Fatalf("enabled before approval: %s", out)
	}
	if out, c := do("approve", "gate"); c != 0 || !strings.Contains(out, ": on") {
		t.Fatalf("approve: %d %s", c, out)
	}
	if out, c := do("list"); c != 0 || !strings.Contains(out, "gate") || !strings.Contains(out, plugin.Fingerprint(base64.StdEncoding.EncodeToString(pub))) {
		t.Fatalf("list: %d %s", c, out)
	}
	if out, c := do("remove", "gate"); c != 0 {
		t.Fatalf("remove: %s", out)
	}
	if _, c := do("bogus", "x"); c != 2 {
		t.Fatal("unknown command accepted")
	}
}
