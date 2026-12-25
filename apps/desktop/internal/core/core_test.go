package core

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

var cli string // the real halyard CLI, built once

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "halyard-desktop-core")
	cli = filepath.Join(dir, "halyard")
	if out, err := exec.Command("go", "build", "-o", cli, "github.com/AnoRebel/halyard/core/cmd/halyard").CombinedOutput(); err != nil {
		os.Stderr.Write(out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func halyard(state string, args ...string) *exec.Cmd {
	c := exec.Command(cli, append([]string{"--state", state}, args...)...)
	c.Env = append(os.Environ(), "HALYARD_FILE_KEY_STORE=1", "NO_COLOR=1")
	return c
}

// fileKeys keeps the device key in a file and receives on a free port, so
// tests don't take the real one (47474).
var fileKeys = engine.Config{FileKeyStore: true, PeerPort: freePort()}

func freePort() int {
	u, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		panic(err)
	}
	defer u.Close()
	return u.LocalAddr().(*net.UDPAddr).Port
}

// An in-process core receives; with the port taken it says why it doesn't.
func TestInProcessReceives(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Start(ctx, t.TempDir(), fileKeys)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	dest := t.TempDir()
	if s, err := c.SetReceiveSettings(ctx, engine.ReceiveSettings{Dest: dest, AskPaired: true}); err != nil || s.Dest != dest {
		t.Fatal(s, err)
	}
	time.Sleep(200 * time.Millisecond)
	if e := c.ReceiveError(); e != "" {
		t.Fatalf("not receiving: %s", e)
	}

	// A second app on another state but the same port can't receive.
	c2, err := Start(ctx, t.TempDir(), fileKeys)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	for i := 0; i < 50 && c2.ReceiveError() == ""; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(c2.ReceiveError(), "port") {
		t.Fatalf("ReceiveError %q", c2.ReceiveError())
	}
}

// pairStates pairs fresh state directories a and b ("b" and "a" to each other)
// and closes both engines, so the states are free again.
func pairStates(t *testing.T) (a, b string) {
	t.Helper()
	a, b = t.TempDir(), t.TempDir()
	ea, err := engine.New(engine.Config{StateDir: a, FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	defer ea.Close()
	eb, err := engine.New(engine.Config{StateDir: b, FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ln, err := transport.Loopback{}.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	o, _ := eb.PairOffer(time.Minute)
	errc := make(chan error, 1)
	go func() { _, err := eb.PairAccept(ctx, ln, o, "a"); errc <- err }()
	if _, err := ea.PairJoin(ctx, ln.Addr().String(), o.Code, "b"); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	return a, b
}

// silentAddr accepts connections and never answers, so a session to it
// stays running until paused.
func silentAddr(t *testing.T) (addr string, close func()) {
	ln, err := transport.Loopback{}.Listen(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

// A session started with the CLI while the desktop app runs the engine shows
// in the app, which can pause and resume it.
func TestInProcessSharesSessionsWithCLI(t *testing.T) {
	a, b := pairStates(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := Start(ctx, a, fileKeys)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Mode != ModeInProcess {
		t.Fatalf("mode %q", c.Mode)
	}

	addr, closeSilent := silentAddr(t)
	send := halyard(a, "send", "--peer", "b@"+addr, "--text", "from the CLI", "--json")
	if err := send.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { send.Process.Kill(); send.Wait() }()

	var id string
	for id == "" && ctx.Err() == nil {
		list, err := c.Sessions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.State == engine.StateRunning {
				id = s.ID
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("the CLI's session never showed in the app")
	}
	if s, err := c.Pause(ctx, id); err != nil || s.State != engine.StatePaused {
		t.Fatalf("pause: %+v %v", s, err)
	}

	// The real recipient takes the address; the app resumes the session.
	closeSilent()
	eb, err := engine.New(engine.Config{StateDir: b, FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	ln, err := eb.Listen(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan engine.SessionInfo, 1)
	go func() { i, _ := eb.ReceiveOnce(ctx, ln, engine.ReceiveOptions{Dest: t.TempDir()}); got <- i }()
	if _, err := c.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	if f, err := c.Wait(ctx, id); err != nil || f.State != engine.StateCompleted {
		t.Fatalf("resume: %+v %v", f, err)
	}
	if ri := <-got; ri.Text == nil || ri.Text.Data != "from the CLI" {
		t.Fatalf("received %+v", ri)
	}
}

// With `halyard daemon` running, the app attaches to it and leaves it
// running on Close.
func TestAttachesToRunningDaemon(t *testing.T) {
	state := t.TempDir()
	d := halyard(state, "daemon")
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { d.Process.Signal(os.Interrupt); d.Wait() }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for {
		if _, err := daemon.Connect(ctx, state); err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("daemon did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	c, err := Start(ctx, state, fileKeys)
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != ModeAttached {
		t.Fatalf("mode %q", c.Mode)
	}
	c.Close()
	if _, err := daemon.Connect(ctx, state); err != nil {
		t.Fatalf("daemon gone after the app closed: %v", err)
	}
}

// Closing an in-process core frees the state for the next one.
func TestInProcessCloseFreesState(t *testing.T) {
	state := t.TempDir()
	ctx := context.Background()
	c, err := Start(ctx, state, fileKeys)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	c2, err := Start(ctx, state, fileKeys)
	if err != nil || c2.Mode != ModeInProcess {
		t.Fatalf("restart: %v", err)
	}
	c2.Close()
}

// The window's Send: an unencrypted send needs the confirmation flag, and a
// confirmed one reaches the engine (here it fails on the unknown peer, after
// the guard).
func TestSendNeedsUnencryptedConfirmation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Start(ctx, t.TempDir(), fileKeys)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := &Service{core: c}
	in := SendInput{Text: "hi", To: []string{"nobody"}, Mode: "none"}
	if _, err := s.Send(ctx, in); !errors.Is(err, errUnconfirmed) {
		t.Fatalf("unconfirmed: %v", err)
	}
	in.Unencrypted = true
	if _, err := s.Send(ctx, in); err == nil || errors.Is(err, errUnconfirmed) {
		t.Fatalf("confirmed: %v", err)
	}
	peers, err := s.Peers(ctx, true, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range peers { // others on this network may run Halyard
		if p.Paired {
			t.Fatalf("paired with %v", p)
		}
	}
}

func TestSize(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "a"), make([]byte, 300), 0o644)
	os.WriteFile(filepath.Join(dir, "sub", "b"), make([]byte, 700), 0o644)
	s := &Service{}
	if n, err := s.Size([]string{dir}); err != nil || n != 1000 {
		t.Fatalf("Size = %d, %v", n, err)
	}
	if _, err := s.Size([]string{filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("a missing path has no size")
	}
}

// Two apps pair with a ticket: one shows its link and waits, the other uses it.
func TestPairWithTicket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a := startedService(t, engine.Config{FileKeyStore: true, PeerPort: freePort()})
	b := startedService(t, engine.Config{FileKeyStore: true, PeerPort: freePort()})
	defer a.Core().Close()
	defer b.Core().Close()
	time.Sleep(200 * time.Millisecond) // both receiving
	waiting := make(chan string, 1)
	go func() { id, _ := a.WaitPaired(ctx); waiting <- id }()
	time.Sleep(100 * time.Millisecond) // subscribed
	it, err := a.IssueTicket(ctx, "tablet")
	if err != nil {
		t.Skip(err) // no network address on this machine
	}
	p, err := b.PairTicket(ctx, "  "+it.Link+"\n", " desk ")
	if err != nil || p.Name != "desk" {
		t.Fatalf("PairTicket: %+v %v", p, err)
	}
	select {
	case id := <-waiting:
		if id == "" || id == p.ID {
			t.Fatalf("WaitPaired returned %q", id)
		}
	case <-ctx.Done():
		t.Fatal("WaitPaired never returned")
	}
}

// WaitPaired fails, not succeeds with no peer, when the event stream ends
// before anyone pairs (the engine stopped).
func TestWaitPairedStreamEnds(t *testing.T) {
	s := startedService(t, fileKeys)
	if s.err != nil {
		t.Fatal(s.err)
	}
	done := make(chan error, 1)
	go func() {
		peer, err := s.WaitPaired(context.Background())
		if err == nil {
			t.Errorf("paired with %q after the stream ended", peer)
		}
		done <- err
	}()
	time.Sleep(200 * time.Millisecond) // the stream is open
	s.Close()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("WaitPaired did not return")
	}
}

func startedService(t *testing.T, cfg engine.Config) *Service { return startedAt(t.TempDir(), cfg) }

func startedAt(dir string, cfg engine.Config) *Service {
	s := NewService(cfg)
	StartService(s, dir, cfg)
	return s
}
