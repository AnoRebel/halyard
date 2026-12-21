package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
)

// signedExample packs examples/plugins/<name> as a signed plugin package.
func signedExample(t *testing.T, name string, caps ...string) string {
	t.Helper()
	dir := t.TempDir()
	wasm := filepath.Join(dir, "plugin.wasm")
	c := exec.Command("go", "build", "-buildmode=c-shared", "-o", wasm, "../../examples/plugins/"+name)
	c.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	code, _ := os.ReadFile(wasm)
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256(code)
	raw, _ := json.Marshal(plugin.Manifest{Name: name, Version: "1.0.0", ABI: plugin.ABI, Description: "test " + name,
		Publisher: base64.StdEncoding.EncodeToString(pub), SHA256: hex.EncodeToString(sum[:]), Capabilities: caps})
	sig, _ := plugin.SignManifest(key, raw)
	os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0o644)
	os.WriteFile(filepath.Join(dir, "plugin.json.sig"), []byte(sig), 0o644)
	return dir
}

// TestPluginCommands: install, approve, list, disable and remove, without
// and then through a daemon; an approved discovery plugin's peer shows in
// "halyard peers".
func TestPluginCommands(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	port := freeAddr(t)[len("127.0.0.1:"):]
	recv := cmd(b, "recv", "--listen", "lan:127.0.0.1:"+port, "--dest", t.TempDir())
	stderr, _ := recv.StderrPipe()
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { recv.Process.Signal(os.Interrupt); recv.Wait() }()
	sc := bufio.NewScanner(stderr)
	for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
	}
	go io.Copy(io.Discard, stderr)

	list := t.TempDir()
	os.WriteFile(filepath.Join(list, "peers.txt"), []byte("lab 127.0.0.1:"+port+"\n"), 0o644)
	pkg := signedExample(t, "peerlist", "discovery:provide", "fs:read:"+list)

	// Without a daemon: the store changes directly.
	out, errOut, code := runCLI(t, a, "plugin", "install", pkg)
	if code != 0 || !strings.Contains(out, "waiting for approval") || !strings.Contains(out, "fs:read:"+list) {
		t.Fatalf("install: %d %s %s", code, out, errOut)
	}
	if _, _, code := runCLI(t, a, "plugin", "enable", "peerlist"); code == 0 {
		t.Fatal("enabled before approval")
	}
	if out, errOut, code := runCLI(t, a, "plugin", "approve", "peerlist"); code != 0 || !strings.Contains(out, ": on") {
		t.Fatalf("approve: %d %s %s", code, out, errOut)
	}

	// The next process loads it: the listed device is found and identified.
	out, errOut, code = runCLI(t, a, "peers", "--source", "plugin:peerlist", "--json")
	var ps []engine.PeerView
	if code != 0 || json.Unmarshal([]byte(out), &ps) != nil {
		t.Fatalf("peers: %d %s %s", code, out, errOut)
	}
	if len(ps) != 1 || ps[0].Name != "b" || !ps[0].Paired {
		t.Fatalf("peers from the plugin: %+v", ps)
	}

	// Through a daemon.
	d := cmd(a, "daemon", "--no-receive")
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { d.Process.Signal(os.Interrupt); d.Wait() }()
	var c *daemon.Client
	for i := 0; i < 600 && c == nil; i++ { // up to 30 s: it compiles the plugin under a loaded test run
		c, _ = daemon.Connect(context.Background(), a)
		time.Sleep(50 * time.Millisecond)
	}
	if c == nil {
		t.Fatal("daemon did not start")
	}
	if out, _, code := runCLI(t, a, "plugin", "disable", "peerlist"); code != 0 || !strings.Contains(out, ": off") {
		t.Fatalf("disable: %d %s", code, out)
	}
	out, _, code = runCLI(t, a, "plugin", "list", "--json")
	var l daemon.PluginList
	if code != 0 || json.Unmarshal([]byte(out), &l) != nil || len(l.Plugins) != 1 || l.Plugins[0].Enabled {
		t.Fatalf("list: %d %s", code, out)
	}
	if _, errOut, code := runCLI(t, a, "plugin", "approve", "nosuch"); code == 0 || !strings.Contains(errOut, "nosuch") {
		t.Fatalf("approve unknown: %d %s", code, errOut)
	}
	if out, _, code := runCLI(t, a, "plugin", "remove", "peerlist"); code != 0 || !strings.Contains(out, "removed") {
		t.Fatalf("remove: %d %s", code, out)
	}
	if l, err := c.Plugins(context.Background()); err != nil || len(l) != 0 {
		t.Fatalf("after remove: %+v %v", l, err)
	}
}
