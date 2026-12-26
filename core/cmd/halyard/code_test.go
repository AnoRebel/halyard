package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
)

var codeRE = regexp.MustCompile(`"code":"([0-9-]+)"`)

// waitCode reads the one-shot code a process prints (as JSON on stderr).
func waitCode(t *testing.T, out *syncBuffer) string {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if m := codeRE.FindStringSubmatch(out.String()); m != nil {
			return m[1]
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no code printed:\n%s", out.String())
	return ""
}

// TestCodeTransfers: two devices that never paired swap files with one-shot
// codes, the code on either side, and neither pairs the other; a wrong code
// fails on both sides.
func TestCodeTransfers(t *testing.T) {
	stunAddr, stop, err := rvstub.STUN()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	srv := rvstub.New(rvstub.Options{STUN: stunAddr})
	defer srv.Close()
	a, b := t.TempDir(), t.TempDir()
	src := filepath.Join(t.TempDir(), "report.txt")
	data := bytes.Repeat([]byte("one-shot code transfer\n"), 5000)
	os.WriteFile(src, data, 0o644)

	check := func(dest string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(dest, "report.txt"))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("received file differs: %v", err)
		}
	}

	// The receiver shows the code.
	dest := t.TempDir()
	recv := cmd(b, "recv", "--server", srv.URL(), "--listen", freeAddr(t), "--code", "--dest", dest, "--json")
	var recvErr syncBuffer
	recv.Stdout, recv.Stderr = &recvErr, &recvErr // with --json, errors go to stdout
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	defer recv.Process.Kill()
	code := waitCode(t, &recvErr)
	if out, errOut, rc := runCLI(t, a, "send", "--server", srv.URL(), "--join", code, src, "--json"); rc != 0 || jsonObj(t, out)["state"] != "completed" {
		t.Fatalf("send --join: %d %s %s", rc, out, errOut)
	}
	if err := recv.Wait(); err != nil {
		t.Fatalf("recv --code: %v\n%s", err, recvErr.String())
	}
	check(dest)

	// The sender shows the code.
	dest = t.TempDir()
	send := cmd(a, "send", "--server", srv.URL(), "--code", src, "--json")
	var sendErr, sendOut syncBuffer
	send.Stderr, send.Stdout = &sendErr, &sendOut
	if err := send.Start(); err != nil {
		t.Fatal(err)
	}
	defer send.Process.Kill()
	code = waitCode(t, &sendErr)
	if out, errOut, rc := runCLI(t, b, "recv", "--server", srv.URL(), "--listen", freeAddr(t), "--join", code, "--dest", dest, "--json"); rc != 0 {
		t.Fatalf("recv --join: %d %s %s", rc, out, errOut)
	}
	if err := send.Wait(); err != nil {
		t.Fatalf("send --code: %v\n%s", err, sendErr.String())
	}
	check(dest)

	// Neither side paired the other.
	for _, st := range []string{a, b} {
		var ps []map[string]any
		out, _, _ := runCLI(t, st, "peers", "--json")
		json.Unmarshal([]byte(out), &ps)
		for _, p := range ps {
			if p["paired"] == true {
				t.Fatalf("a code paired a device: %s", out)
			}
		}
	}

	// A wrong code fails on both sides and burns the code.
	recv = cmd(b, "recv", "--server", srv.URL(), "--listen", freeAddr(t), "--code", "--dest", t.TempDir(), "--json")
	var recvOut syncBuffer
	recvErr = syncBuffer{}
	recv.Stderr, recv.Stdout = &recvErr, &recvOut
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	defer recv.Process.Kill()
	code = waitCode(t, &recvErr)
	slot, _, _ := strings.Cut(code, "-")
	wrong := slot + "-0000-0000"
	if wrong == code {
		wrong = slot + "-0000-0001"
	}
	if _, errOut, rc := runCLI(t, a, "send", "--server", srv.URL(), "--join", wrong, "--text", "x"); rc == 0 || !strings.Contains(strings.ToLower(errOut), "wrong code") {
		t.Fatalf("wrong code accepted: %d %s", rc, errOut)
	}
	if err := recv.Wait(); err == nil || !strings.Contains(strings.ToLower(recvOut.String()), "wrong code") {
		t.Fatalf("receiver after a wrong code: %v\n%s%s", err, recvOut.String(), recvErr.String())
	}
	if _, errOut, rc := runCLI(t, a, "send", "--server", srv.URL(), "--join", code, "--text", "x"); rc == 0 {
		t.Fatalf("a burnt code still works: %s", errOut)
	}
}

// TestAnonymousCodes: --anonymous code transfers in both directions leave the
// anonymous side's state folder untouched, and --anonymous is refused where
// a paired device or this device's key is involved.
func TestAnonymousCodes(t *testing.T) {
	stunAddr, stop, err := rvstub.STUN()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	srv := rvstub.New(rvstub.Options{STUN: stunAddr})
	defer srv.Close()
	anon := filepath.Join(t.TempDir(), "never-created")
	b := t.TempDir()
	src := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(src, []byte("from a stranger"), 0o644)

	// The anonymous side sends to a code.
	dest := t.TempDir()
	recv := cmd(b, "recv", "--server", srv.URL(), "--listen", freeAddr(t), "--code", "--dest", dest, "--json")
	var recvErr syncBuffer
	recv.Stdout, recv.Stderr = &recvErr, &recvErr // with --json, errors go to stdout
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	defer recv.Process.Kill()
	code := waitCode(t, &recvErr)
	out, errOut, rc := runCLI(t, anon, "send", "--anonymous", "--server", srv.URL(), "--join", code, src, "--json")
	if rc != 0 || jsonObj(t, out)["state"] != "completed" || jsonObj(t, out)["anonymous"] != true {
		t.Fatalf("send --anonymous --join: %d %s %s", rc, out, errOut)
	}
	if err := recv.Wait(); err != nil {
		t.Fatalf("recv --code: %v\n%s", err, recvErr.String())
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "note.txt")); string(got) != "from a stranger" {
		t.Fatalf("received %q", got)
	}

	// The anonymous side receives with a code.
	dest = t.TempDir()
	send := cmd(b, "send", "--server", srv.URL(), "--code", src, "--json")
	var sendErr syncBuffer
	send.Stderr = &sendErr
	if err := send.Start(); err != nil {
		t.Fatal(err)
	}
	defer send.Process.Kill()
	code = waitCode(t, &sendErr)
	if out, errOut, rc := runCLI(t, anon, "recv", "--anonymous", "--server", srv.URL(), "--listen", freeAddr(t), "--join", code, "--dest", dest, "--json"); rc != 0 || jsonObj(t, out)["anonymous"] != true {
		t.Fatalf("recv --anonymous --join: %d %s %s", rc, out, errOut)
	}
	if err := send.Wait(); err != nil {
		t.Fatalf("send --code: %v\n%s", err, sendErr.String())
	}
	if _, err := os.Stat(anon); !os.IsNotExist(err) {
		t.Fatalf("the anonymous runs touched the state folder: %v", err)
	}

	for _, args := range [][]string{
		{"send", "--anonymous", "--peer", "laptop", src},
		{"send", "--anonymous", "--server", srv.URL(), "--join", "1-2-3", "--peer", "laptop", src},
		{"recv", "--anonymous"},
		{"drop", "send", "--anonymous", "--to", "laptop", src},
		{"drop", "get", "--anonymous", "3fa9"},
	} {
		if _, errOut, rc := runCLI(t, anon, args...); rc != 2 || !strings.Contains(strings.ToLower(errOut), "--anonymous") {
			t.Errorf("%v: want a usage error about --anonymous, got %d %s", args, rc, errOut)
		}
	}
}
