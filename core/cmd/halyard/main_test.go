package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
)

var bin string

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "halyard-cli-test")
	bin = filepath.Join(dir, "halyard")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		os.Stderr.Write(out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func cmd(state string, args ...string) *exec.Cmd {
	c := exec.Command(bin, append([]string{"--state", state}, args...)...)
	c.Env = append(os.Environ(), "HALYARD_FILE_KEY_STORE=1", "NO_COLOR=1")
	return c
}

func runCLI(t *testing.T, state string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	c := cmd(state, args...)
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	err := c.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return o.String(), e.String(), code
}

func jsonObj(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("not one JSON object: %v\n%s", err, s)
	}
	return m
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestVersionJSON(t *testing.T) {
	out, _, code := runCLI(t, t.TempDir(), "version", "--json")
	if code != 0 || jsonObj(t, out)["version"] == "" {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestExitCodesAndJSONErrors(t *testing.T) {
	st := t.TempDir()
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"send", "--peer", "x", "--encrypt", "none", "f"}, exitUsage}, // needs confirmation, stdin not a TTY
		{[]string{"send", "f"}, exitUsage},                                     // no --peer
		{[]string{"send", "--peer", "x", "--encrypt", "bogus", "f"}, exitUsage},
		{[]string{"send", "--bogus-flag"}, exitUsage},
		{[]string{"send", "--peer", "nobody", "f"}, exitFailure}, // unknown peer
		{[]string{"resume", "nosuchsession"}, exitFailure},
		{[]string{"status", "nosuchsession"}, exitFailure},
	} {
		out, _, code := runCLI(t, st, append(tc.args, "--json")...)
		if code != tc.code {
			t.Errorf("%v: exit %d, want %d", tc.args, code, tc.code)
		}
		if tc.args[1] != "--bogus-flag" {
			if e, _ := jsonObj(t, out)["error"].(string); e == "" {
				t.Errorf("%v: no JSON error: %s", tc.args, out)
			}
		}
	}
	out, _, code := runCLI(t, st, "status", "--json")
	if code != 0 || jsonObj(t, out)["sessions"] == nil {
		t.Fatalf("status: %d %s", code, out)
	}
}

// TestTwoProcessTransfer pairs two state dirs and sends a file between two
// halyard processes over the loopback transport.
// TestTwoProcessTransfer pairs two state dirs and sends a file between two
// processes, over loopback TCP and over the LAN QUIC transport.
func TestTwoProcessTransfer(t *testing.T) {
	for _, tc := range []struct{ name, prefix string }{{"loopback", ""}, {"lan", "lan:"}} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := t.TempDir(), t.TempDir()
			recvAddr := tc.prefix + freeAddr(t)
			pairCLI(t, a, b)

			// B receives once; A sends.
			dest := t.TempDir()
			recv := cmd(b, "recv", "--listen", recvAddr, "--dest", dest)
			stderr, _ := recv.StderrPipe()
			var rout bytes.Buffer
			recv.Stdout = &rout
			if err := recv.Start(); err != nil {
				t.Fatal(err)
			}
			sc := bufio.NewScanner(stderr)
			for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
			}
			go io.Copy(io.Discard, stderr)

			src := filepath.Join(t.TempDir(), "hello.txt")
			data := []byte(strings.Repeat("halyard over "+tc.name+"\n", 10_000))
			os.WriteFile(src, data, 0o644)
			out, errOut, c := runCLI(t, a, "send", "--peer", "b@"+recvAddr, src, "--json")
			if c != 0 || jsonObj(t, out)["state"] != "completed" || jsonObj(t, out)["path"] != tc.name {
				t.Fatalf("send: %d %s %s", c, out, errOut)
			}
			// A finished transfer keeps its average speed; nothing is left.
			p := jsonObj(t, out)["peers"].([]any)[0].(map[string]any)
			if avg, _ := p["average_bytes_per_second"].(float64); avg <= 0 || p["eta_seconds"] != nil || p["bytes_per_second"] != nil {
				t.Fatalf("send speed: %v", p)
			}
			if err := recv.Wait(); err != nil {
				t.Fatalf("recv: %v %s", err, rout.String())
			}
			if !strings.Contains(rout.String(), "/s") || !strings.Contains(rout.String(), "average ") {
				t.Fatalf("recv summary lacks the average speed:\n%s", rout.String())
			}
			got, _ := os.ReadFile(filepath.Join(dest, "hello.txt"))
			if !bytes.Equal(got, data) {
				t.Fatal("received file differs")
			}
		})
	}
}

// pairCLI pairs state dirs a and b with the CLI; a calls b "b", b calls a "a".
func pairCLI(t *testing.T, a, b string) {
	t.Helper()
	pairAddr := freeAddr(t)
	// Pair: B shows a code, A enters it.
	offer := cmd(b, "pair", "--addr", pairAddr, "--name", "a")
	stderr, _ := offer.StderrPipe()
	if err := offer.Start(); err != nil {
		t.Fatal(err)
	}
	code := ""
	sc := bufio.NewScanner(stderr)
	re := regexp.MustCompile(`\d{4}-\d{4}`)
	for sc.Scan() {
		if m := re.FindString(sc.Text()); m != "" {
			code = m
			break
		}
	}
	go io.Copy(io.Discard, stderr)
	if code == "" {
		t.Fatal("no pairing code shown")
	}
	if out, errOut, c := runCLI(t, a, "pair", code, "--addr", pairAddr, "--name", "b", "--json"); c != 0 {
		t.Fatalf("pair join: %d %s %s", c, out, errOut)
	}
	if err := offer.Wait(); err != nil {
		t.Fatal("pair offer:", err)
	}

}

func waitListening(addr string) {
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestDaemonPauseResume starts a session through the daemon API, then
// pauses, inspects, and resumes it with the CLI.
func TestDaemonPauseResume(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)

	d := cmd(a, "daemon", "--no-receive")
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { d.Process.Signal(os.Interrupt); d.Wait() }()
	var c *daemon.Client
	for i := 0; i < 100 && c == nil; i++ {
		c, _ = daemon.Connect(context.Background(), a)
		time.Sleep(50 * time.Millisecond)
	}
	if c == nil {
		t.Fatal("daemon did not start")
	}

	// Recipient address that accepts but never answers: the session stays running.
	silent, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := silent.Addr().String()
	go func() {
		for {
			conn, err := silent.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
		}
	}()
	info, err := c.Send(context.Background(), engine.SendRequest{Text: "via daemon", To: []engine.Target{{Peer: "b", Addr: addr}}})
	if err != nil {
		t.Fatal(err)
	}
	out, _, code := runCLI(t, a, "status", "--json")
	if code != 0 || !strings.Contains(out, info.ID) || !strings.Contains(out, `"running"`) {
		t.Fatalf("status: %d %s", code, out)
	}
	if out, _, code := runCLI(t, a, "pause", info.ID, "--json"); code != 0 || jsonObj(t, out)["state"] != "paused" {
		t.Fatalf("pause: %d %s", code, out)
	}

	// Now let the real receiver take that address, and resume via the CLI.
	silent.Close()
	dest := t.TempDir()
	recv := cmd(b, "recv", "--listen", addr, "--dest", dest, "--json")
	var rout bytes.Buffer
	recv.Stdout = &rout
	recv.Start()
	waitListening(addr)
	if out, errOut, code := runCLI(t, a, "resume", info.ID, "--json"); code != 0 || jsonObj(t, out)["state"] != "completed" {
		t.Fatalf("resume: %d %s %s", code, out, errOut)
	}
	recv.Wait()
	if txt, _ := jsonObj(t, rout.String())["text"].(map[string]any); txt["data"] != "via daemon" {
		t.Fatalf("recv: %s", rout.String())
	}
}

// TestSendGoesThroughDaemon: with a daemon (or the desktop app) running,
// `halyard send` starts the session there, so both show it; a second engine
// on the same state (`recv`) is refused.
func TestSendGoesThroughDaemon(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	d := cmd(a, "daemon", "--no-receive")
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { d.Process.Signal(os.Interrupt); d.Wait() }()
	var c *daemon.Client
	for i := 0; i < 100 && c == nil; i++ {
		c, _ = daemon.Connect(context.Background(), a)
		time.Sleep(50 * time.Millisecond)
	}
	if c == nil {
		t.Fatal("daemon did not start")
	}

	addr := freeAddr(t)
	dest := t.TempDir()
	recv := cmd(b, "recv", "--listen", addr, "--dest", dest, "--json")
	recv.Start()
	waitListening(addr)
	out, errOut, code := runCLI(t, a, "send", "--peer", "b@"+addr, "--text", "through the daemon", "--json")
	if code != 0 { // --json prints no progress; the daemon listing below is the check
		recv.Process.Kill() // it would wait for a sender that never came
		recv.Wait()
		t.Fatalf("send: %d %s %s", code, out, errOut)
	}
	recv.Wait()
	id, _ := jsonObj(t, out)["id"].(string)
	list, err := c.Sessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range list {
		found = found || s.ID == id
	}
	if id == "" || !found {
		t.Fatalf("session %q not in the daemon: %+v", id, list)
	}

	if _, errOut, code := runCLI(t, a, "recv", "--listen", freeAddr(t), "--dest", t.TempDir()); code == 0 || !strings.Contains(errOut, "is using") {
		t.Fatalf("second engine on the daemon's state: %d %s", code, errOut)
	}
}

// TestPeersAndSendBySource: with a (fake) Tailscale CLI listing the receiver,
// `peers` shows it with the tailscale source and `send --source tailscale`
// reaches it over that path.
func TestPeersAndSendBySource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake tailscale CLI is a shell script")
	}
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	port := freeAddr(t)[len("127.0.0.1:"):]

	dest := t.TempDir()
	recv := cmd(b, "recv", "--listen", "lan:127.0.0.1:"+port, "--dest", dest)
	stderr, _ := recv.StderrPipe()
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(stderr)
	for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
	}
	go io.Copy(io.Discard, stderr)

	// Only the fake tailscale on PATH: no real Tailscale or NetBird.
	fake := t.TempDir()
	os.WriteFile(filepath.Join(fake, "tailscale"), []byte("#!/bin/sh\n"+
		`echo '{"BackendState": "Running", "Peer": {"nodekey:b": {"HostName": "b-host",`+
		` "DNSName": "b-host.tail1.ts.net.", "TailscaleIPs": ["127.0.0.1"], "Online": true}}}'`+"\n"), 0o755)
	as := func(args ...string) (string, string, int) {
		c := cmd(a, args...)
		c.Env = append(c.Env, "PATH="+fake, "HALYARD_PEER_PORT="+port)
		var o, e bytes.Buffer
		c.Stdout, c.Stderr = &o, &e
		c.Run()
		return o.String(), e.String(), c.ProcessState.ExitCode()
	}

	out, errOut, code := as("peers", "--source", "tailscale", "--json")
	var ps []engine.PeerView
	if code != 0 || json.Unmarshal([]byte(out), &ps) != nil {
		t.Fatalf("peers: %d %s %s", code, out, errOut)
	}
	if len(ps) != 1 || ps[0].Name != "b" || !ps[0].Paired || strings.Join(ps[0].Sources, ",") != "tailscale" {
		t.Fatalf("peers: %+v", ps)
	}
	if out, _, _ := as("peers", "--source", "tailscale"); !strings.Contains(out, "tailscale") || !strings.Contains(out, "yes") {
		t.Fatalf("table:\n%s", out)
	}

	out, errOut, code = as("send", "--peer", "b", "--source", "tailscale", "--text", "via the tailnet", "--json")
	if code != 0 || jsonObj(t, out)["path"] != "tailscale" {
		t.Fatalf("send: %d %s %s", code, out, errOut)
	}
	if err := recv.Wait(); err != nil {
		t.Fatal("recv:", err)
	}
}

// TestSendThroughServer: with --server, an unpinned send hole-punches, and a
// send pinned to the relay goes through it; recv accepts on both.
func TestSendThroughServer(t *testing.T) {
	stunAddr, stop, err := rvstub.STUN()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	srv := rvstub.New(rvstub.Options{STUN: stunAddr})
	defer srv.Close()
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)

	listen := freeAddr(t)
	recv := cmd(b, "recv", "--server", srv.URL(), "--listen", listen, "--dest", t.TempDir(), "--keep", "--json")
	var recvOut syncBuffer
	recv.Stdout = &recvOut
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	defer recv.Process.Kill()
	waitListening(listen) // server listeners open before this one

	var sent engine.SessionInfo
	out, errOut, code := runCLI(t, a, "send", "--server", srv.URL(), "--peer", "b", "--text", "punched", "--json")
	if code != 0 || json.Unmarshal([]byte(out), &sent) != nil || sent.Peers[0].Path != "quic" {
		t.Fatalf("punched send: %d %s %s", code, out, errOut)
	}
	before := len(srv.Carried())
	out, errOut, code = runCLI(t, a, "send", "--server", srv.URL(), "--peer", "b@relay:"+sent.Peers[0].ID, "--text", "relayed", "--json")
	if code != 0 || json.Unmarshal([]byte(out), &sent) != nil || sent.Peers[0].Path != "relay" || len(srv.Carried()) == before {
		t.Fatalf("relay send: %d %s %s", code, out, errOut)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(recvOut.String(), "relayed") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if s := recvOut.String(); !strings.Contains(s, "punched") || !strings.Contains(s, "relayed") {
		t.Fatalf("recv output:\n%s", s)
	}
}

// syncBuffer is a bytes.Buffer safe to read while a process writes to it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestCancel(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	// Nothing listens on port 1: the send fails and stays resumable.
	out, _, code := runCLI(t, a, "send", "--peer", "b@127.0.0.1:1", "--json", "--text", "never mind")
	if code == 0 {
		t.Fatalf("send to a dead address succeeded: %s", out)
	}
	id, _ := jsonObj(t, out)["id"].(string)
	if id == "" {
		t.Fatalf("no session id: %s", out)
	}
	if out, _, _ := runCLI(t, a, "status", "--json"); !strings.Contains(out, id) {
		t.Fatalf("not listed before cancel: %s", out)
	}
	if out, errOut, code := runCLI(t, a, "cancel", id, "--json"); code != 0 || jsonObj(t, out)["state"] != "canceled" {
		t.Fatalf("cancel: %d %s %s", code, out, errOut)
	}
	if out, _, _ := runCLI(t, a, "status", "--json"); strings.Contains(out, id) {
		t.Fatalf("still listed: %s", out)
	}
	if _, errOut, code := runCLI(t, a, "cancel", id); code == 0 || !strings.Contains(strings.ToLower(errOut), "no session") {
		t.Fatalf("second cancel: %d %s", code, errOut)
	}
}
