package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/daemon"
)

func TestGrantAndRemote(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	shared := t.TempDir()
	data := bytes.Repeat([]byte("remote read\n"), 50_000)
	os.WriteFile(filepath.Join(shared, "big.txt"), data, 0o644)

	// b grants a its folder, read-only.
	out, errOut, code := runCLI(t, b, "grant", "add", "--peer", "a", shared, "--expires", "1h", "--json")
	if code != 0 {
		t.Fatalf("grant add: %d %s %s", code, out, errOut)
	}
	g := jsonObj(t, out)
	id, _ := g["id"].(string)
	if g["state"] != "active" || g["write"] == true || g["peer_name"] != "a" || g["expires"] == nil {
		t.Fatalf("grant: %v", g)
	}
	if _, _, code := runCLI(t, b, "grant", "add", "--peer", "a", "relative/dir"); code == 0 {
		t.Fatal("grant of a missing folder accepted")
	}
	out, _, _ = runCLI(t, b, "grant", "list")
	if !strings.Contains(out, id) || !strings.Contains(out, "active") || !strings.Contains(out, "read ") {
		t.Fatalf("grant list:\n%s", out)
	}

	// b receives (and so answers remote requests); a reads.
	addr := freeAddr(t)
	recv := cmd(b, "recv", "--keep", "--listen", addr, "--dest", t.TempDir())
	stderr, _ := recv.StderrPipe()
	recv.Start()
	defer func() { recv.Process.Kill(); recv.Wait() }()
	sc := bufio.NewScanner(stderr)
	for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
	}
	go io.Copy(io.Discard, stderr)

	name := filepath.Base(shared)
	remote := func(args ...string) (string, string, int) {
		return runCLI(t, a, append([]string{"remote", "--peer", "b", "--addr", addr}, args...)...)
	}
	out, errOut, code = remote("ls")
	if code != 0 || !strings.Contains(out, name) || !strings.Contains(out, id) {
		t.Fatalf("roots: %d %s %s", code, out, errOut)
	}
	out, _, code = remote("ls", name, "--json")
	if es, _ := jsonObj(t, out)["entries"].([]any); code != 0 || len(es) != 1 {
		t.Fatalf("ls: %d %s", code, out)
	}
	dst := filepath.Join(t.TempDir(), "got.txt")
	if out, errOut, code = remote("get", name+"/big.txt", dst); code != 0 {
		t.Fatalf("get: %d %s %s", code, out, errOut)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, data) {
		t.Fatal("read file differs")
	}
	if _, errOut, code = remote("put", dst, name+"/copy.txt"); code == 0 || !strings.Contains(errOut, "denied") {
		t.Fatalf("put on a read-only grant: %d %s", code, errOut)
	}
	if _, errOut, code = remote("get", name+"/../etc/passwd", dst); code == 0 || !strings.Contains(errOut, "denied") {
		t.Fatalf("traversal: %d %s", code, errOut)
	}

	// Made writable, a can write.
	if _, errOut, code = runCLI(t, b, "grant", "edit", id, "--write"); code != 0 {
		t.Fatalf("edit: %s", errOut)
	}
	if out, errOut, code = remote("put", dst, name+"/in/copy.txt"); code != 0 {
		t.Fatalf("put: %d %s %s", code, out, errOut)
	}
	if got, _ := os.ReadFile(filepath.Join(shared, "in", "copy.txt")); !bytes.Equal(got, data) {
		t.Fatal("written file differs")
	}

	// Through a's daemon too.
	d := cmd(a, "daemon", "--no-receive")
	d.Start()
	defer func() { d.Process.Signal(os.Interrupt); d.Wait() }()
	var c *daemon.Client
	for i := 0; i < 100 && c == nil; i++ {
		c, _ = daemon.Connect(context.Background(), a)
		time.Sleep(50 * time.Millisecond)
	}
	if c == nil {
		t.Fatal("daemon did not start")
	}
	if out, errOut, code = remote("stat", name+"/big.txt", "--json"); code != 0 || jsonObj(t, out)["entry"] == nil {
		t.Fatalf("stat through the daemon: %d %s %s", code, out, errOut)
	}

	// Revoked: refused.
	if out, errOut, code = runCLI(t, b, "grant", "revoke", id, "--json"); code != 0 || jsonObj(t, out)["state"] != "revoked" {
		t.Fatalf("revoke: %d %s %s", code, out, errOut)
	}
	if out, _, code = remote("ls", name); code == 0 {
		t.Fatalf("ls after revoke: %s", out)
	}
}

// TestShareWithCode: a device that never paired joins a share's code once,
// then keeps using the share by name until it stops.
func TestShareWithCode(t *testing.T) {
	stunAddr, stop, err := rvstub.STUN()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	srv := rvstub.New(rvstub.Options{STUN: stunAddr})
	defer srv.Close()
	a, b := t.TempDir(), t.TempDir()
	shared := t.TempDir()
	os.WriteFile(filepath.Join(shared, "notes.txt"), []byte("shared by code"), 0o644)

	share := cmd(b, "share", "--server", srv.URL(), shared, "--json")
	var shareErr syncBuffer
	share.Stderr = &shareErr
	if err := share.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { share.Process.Kill(); share.Wait() }()
	code := waitCode(t, &shareErr)

	out, errOut, rc := runCLI(t, a, "remote", "--server", srv.URL(), "--join", code, "--name", "pal", "ls", "--json")
	if rc != 0 {
		t.Fatalf("join: %d %s %s", rc, out, errOut)
	}
	if rs, _ := jsonObj(t, out)["roots"].([]any); len(rs) != 1 {
		t.Fatalf("roots: %s", out)
	}
	dst := filepath.Join(t.TempDir(), "n.txt")
	if out, errOut, rc = runCLI(t, a, "remote", "--server", srv.URL(), "--peer", "pal", "get", filepath.Base(shared)+"/notes.txt", dst); rc != 0 {
		t.Fatalf("get by name: %d %s %s", rc, out, errOut)
	}
	if got, _ := os.ReadFile(dst); string(got) != "shared by code" {
		t.Fatalf("got %q", got)
	}
	if _, _, rc = runCLI(t, a, "remote", "--server", srv.URL(), "--peer", "pal", "put", dst, filepath.Base(shared)+"/x.txt"); rc == 0 {
		t.Fatal("put on a read-only share")
	}
	// The contact isn't a paired device.
	if out, _, _ = runCLI(t, a, "peers", "--no-latency", "--wait", "0s", "--json"); strings.Contains(out, "pal") {
		t.Fatalf("contact listed as a peer:\n%s", out)
	}

	share.Process.Signal(os.Interrupt)
	share.Wait()
	if out, _, _ = runCLI(t, b, "grant", "list", "--json"); strings.Contains(out, shared) {
		t.Fatalf("share grant left after stopping:\n%s", out)
	}
}
