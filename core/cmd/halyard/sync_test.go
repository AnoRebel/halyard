package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncCommands(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	fa, fb := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(fa, "a.txt"), []byte("from a"), 0o644)
	os.WriteFile(filepath.Join(fb, "b.txt"), []byte("from b"), 0o644)

	out, errOut, code := runCLI(t, a, "sync", "add", "--peer", "b", fa, "--exclude", "*.tmp", "--json")
	if code != 0 {
		t.Fatalf("sync add: %d %s %s", code, out, errOut)
	}
	p := jsonObj(t, out)
	id, _ := p["id"].(string)
	if id == "" || p["policy"] != "keep-both" || p["enabled"] != true || p["peer_name"] != "b" {
		t.Fatalf("pair: %v", p)
	}
	if _, _, code := runCLI(t, a, "sync", "add", "--peer", "b", fa); code == 0 {
		t.Fatal("overlapping pair accepted")
	}
	if _, _, code := runCLI(t, b, "sync", "add", "--peer", "a", "--id", id, "--policy", "coin-flip", fb); code == 0 {
		t.Fatal("unknown policy accepted")
	}
	if out, errOut, code := runCLI(t, b, "sync", "add", "--peer", "a", "--id", id, fb); code != 0 {
		t.Fatalf("join: %s %s", out, errOut)
	}

	addr := freeAddr(t)
	recv := cmd(b, "recv", "--keep", "--listen", addr, "--dest", t.TempDir())
	stderr, _ := recv.StderrPipe()
	recv.Start()
	defer func() { recv.Process.Kill(); recv.Wait() }()
	sc := bufio.NewScanner(stderr)
	for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
	}
	go io.Copy(io.Discard, stderr)

	out, _, code = runCLI(t, a, "sync", "run", id, "--addr", addr, "--dry-run")
	if code != 0 || !strings.Contains(out, "would be received (1)") || !strings.Contains(out, "would be sent (1)") {
		t.Fatalf("dry run (%d):\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(fb, "a.txt")); err == nil {
		t.Fatal("dry run changed files")
	}
	out, errOut, code = runCLI(t, a, "sync", "run", id, "--addr", addr)
	if code != 0 || !strings.Contains(out, "received (1)") {
		t.Fatalf("run (%d): %s %s", code, out, errOut)
	}
	for _, f := range []string{filepath.Join(fa, "b.txt"), filepath.Join(fb, "a.txt")} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("%s not synced", f)
		}
	}
	if out, _, _ = runCLI(t, a, "sync", "run", id, "--addr", addr); !strings.Contains(out, "Already in sync") {
		t.Fatalf("second run:\n%s", out)
	}
	out, _, _ = runCLI(t, a, "sync", "list")
	if !strings.Contains(out, id) || !strings.Contains(out, ", ok") || !strings.Contains(out, "keep-both") {
		t.Fatalf("list:\n%s", out)
	}
	// Left out on a: b's folder doesn't come, and isn't touched.
	os.MkdirAll(filepath.Join(fb, "Videos"), 0o755)
	os.WriteFile(filepath.Join(fb, "Videos", "x.mp4"), []byte("video"), 0o644)
	if out, errOut, code := runCLI(t, a, "sync", "skip", id, "Videos/"); code != 0 || !strings.Contains(out, "Left out on this device: Videos") {
		t.Fatalf("skip (%d): %s %s", code, out, errOut)
	}
	if _, _, code := runCLI(t, a, "sync", "skip", id, "../up"); code == 0 {
		t.Fatal("a folder outside the synced one accepted")
	}
	for range 2 {
		runCLI(t, a, "sync", "run", id, "--addr", addr)
	}
	if _, err := os.Stat(filepath.Join(fa, "Videos")); err == nil {
		t.Fatal("a left out folder was synced")
	}
	if _, err := os.Stat(filepath.Join(fb, "Videos", "x.mp4")); err != nil {
		t.Fatal("a left out folder was deleted on the other device")
	}
	if out, _, _ := runCLI(t, a, "sync", "folders", id); !strings.Contains(out, "Videos") || !strings.Contains(out, "left out") {
		t.Fatalf("folders:\n%s", out)
	}
	if out, _, code := runCLI(t, a, "sync", "unskip", id, "Videos"); code != 0 || !strings.Contains(out, "Everything") {
		t.Fatalf("unskip: %s", out)
	}
	runCLI(t, a, "sync", "run", id, "--addr", addr)
	if _, err := os.Stat(filepath.Join(fa, "Videos", "x.mp4")); err != nil {
		t.Fatal("a folder synced again didn't come")
	}
	if _, _, code := runCLI(t, a, "sync", "off", id); code != 0 {
		t.Fatal("off")
	}
	if out, _, _ := runCLI(t, a, "sync", "list", "--json"); !strings.Contains(out, `"enabled": false`) {
		t.Fatalf("off not saved:\n%s", out)
	}
	if _, _, code := runCLI(t, a, "sync", "remove", id); code != 0 {
		t.Fatal("remove")
	}
	if _, err := os.Stat(filepath.Join(fa, "a.txt")); err != nil {
		t.Fatal("remove deleted files")
	}
	if out, _, _ := runCLI(t, a, "sync", "list"); !strings.Contains(out, "No sync pairs") {
		t.Fatalf("after remove:\n%s", out)
	}
}
