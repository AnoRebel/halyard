package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/peers"
)

func TestReceiveSettings(t *testing.T) {
	t.Setenv("XDG_DOWNLOAD_DIR", "/dl")
	e := newEngine(t)
	if got := e.ReceiveSettings(); got.Dest != "/dl/Halyard" || got.AskPaired {
		t.Fatalf("defaults: %+v", got)
	}
	if e.SetReceiveSettings(ReceiveSettings{Dest: "rel"}) == nil {
		t.Fatal("relative destination accepted")
	}
	if err := e.SetReceiveSettings(ReceiveSettings{Dest: "/elsewhere", AskPaired: true}); err != nil {
		t.Fatal(err)
	}
	if got := e.ReceiveSettings(); got.Dest != "/elsewhere" || !got.AskPaired {
		t.Fatalf("saved: %+v", got)
	}
}

// waitRequest waits until e has one request and returns it.
func waitRequest(t *testing.T, e *Engine) Request {
	t.Helper()
	for range 200 {
		if rs := e.Requests(); len(rs) == 1 {
			return rs[0]
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("no request")
	return Request{}
}

func TestReceiveWithSettings(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	dest := filepath.Join(t.TempDir(), "in") // created on first use
	b.SetReceiveSettings(ReceiveSettings{Dest: dest})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	go b.Receive(ctx, ln, ReceiveOptions{UseSettings: true, Dest: "/ignored"})
	send := func(name string) SessionInfo {
		t.Helper()
		src := filepath.Join(t.TempDir(), name)
		os.WriteFile(src, []byte("hello "+name), 0o644)
		i, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	wait := func(i SessionInfo) string {
		t.Helper()
		f, _ := a.Wait(ctx, i.ID)
		return f.Peers[0].State
	}

	// Paired, default settings: received without asking.
	if s := wait(send("one.txt")); s != StateCompleted {
		t.Fatalf("paired default: %s", s)
	}
	if _, err := os.Stat(filepath.Join(dest, "one.txt")); err != nil {
		t.Fatal(err)
	}

	// Asking: nothing written until accepted; declining tells the sender.
	b.SetReceiveSettings(ReceiveSettings{Dest: dest, AskPaired: true})
	i := send("two.txt")
	r := waitRequest(t, b)
	if r.Session != i.ID || !r.Paired || r.Files != 1 || len(r.Names) != 1 || r.Names[0] != "two.txt" || r.PeerName != "a" {
		t.Fatalf("request: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dest, "two.txt")); err == nil {
		t.Fatal("written before it was accepted")
	}
	if ss := b.Sessions(); !slices.ContainsFunc(ss, func(s SessionInfo) bool { return s.State == StateAsking }) {
		t.Fatalf("no session asking: %+v", ss)
	}
	if err := b.Answer(r.Session, false); err != nil {
		t.Fatal(err)
	}
	if s := wait(i); s != StateDeclined {
		t.Fatalf("declined: %s", s)
	}
	if b.Answer(r.Session, true) != ErrNoRequest {
		t.Fatal("answered twice")
	}

	i = send("three.txt")
	b.Answer(waitRequest(t, b).Session, true)
	if s := wait(i); s != StateCompleted {
		t.Fatalf("accepted: %s", s)
	}
	if _, err := os.Stat(filepath.Join(dest, "three.txt")); err != nil {
		t.Fatal(err)
	}
	if len(b.Requests()) != 0 {
		t.Fatalf("left over: %+v", b.Requests())
	}
}

// A finished session ends with an event of its own (no peer) whose kind is
// its final state, so followers that read the session on each event see it.
func TestSessionEndEvent(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	b.SetReceiveSettings(ReceiveSettings{Dest: t.TempDir(), AskPaired: true})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	evs, stop := b.Events(64)
	defer stop()
	ln, _ := b.Listen(ctx, "")
	go b.Receive(ctx, ln, ReceiveOptions{UseSettings: true})
	for _, accept := range []bool{true, false} {
		src := filepath.Join(t.TempDir(), "f.txt")
		os.WriteFile(src, []byte("x"), 0o644)
		i, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
		if err != nil {
			t.Fatal(err)
		}
		b.Answer(waitRequest(t, b).Session, accept)
		want := map[bool]string{true: StateCompleted, false: StateDeclined}[accept]
		for {
			var ev events.Event
			select {
			case ev = <-evs:
			case <-ctx.Done():
				t.Fatalf("no end event for the %s session", want)
			}
			if ev.Session != i.ID || ev.Peer != "" || ev.Kind == "requested" {
				continue
			}
			var state string
			for _, s := range b.Sessions() {
				if s.ID == i.ID {
					state = s.State
				}
			}
			if ev.Kind != want || state != want {
				t.Fatalf("end event %q, session %q, want %q", ev.Kind, state, want)
			}
			break
		}
	}
}

// A received folder lists its files, not the folder itself.
func TestReceivedPathsAreFiles(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dest := t.TempDir()
	ln, _ := b.Listen(ctx, "")
	done := make(chan SessionInfo, 1)
	go b.Receive(ctx, ln, ReceiveOptions{Dest: dest, OnDone: func(i SessionInfo) { done <- i }})
	dir := filepath.Join(t.TempDir(), "box")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("b"), 0o644)
	if _, err := a.Send(ctx, SendRequest{Paths: []string{dir}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case i := <-done:
		slices.Sort(i.Paths)
		if want := []string{"box/a.txt", "box/sub/b.txt"}; !slices.Equal(i.Paths, want) {
			t.Fatalf("paths %q, want %q", i.Paths, want)
		}
	case <-ctx.Done():
		t.Fatal("not received")
	}
}

// A receive shows its size while it runs, so apps can show progress and time left.
func TestReceivingShowsItsSize(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	running := make(chan SessionInfo, 1)
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir(), Accept: func(m *manifest.Manifest, _ peers.Peer) bool {
		for _, i := range b.Sessions() {
			if i.ID == m.SessionID {
				running <- i
			}
		}
		return true
	}})
	file := filepath.Join(t.TempDir(), "f.bin")
	os.WriteFile(file, make([]byte, 5000), 0o600)
	info, err := a.Send(ctx, SendRequest{Paths: []string{file}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case i := <-running:
		if i.State != StateRunning || i.TotalBytes != 5000 || i.Mode != "e2e" {
			t.Fatalf("running receive: %+v", i)
		}
	case <-ctx.Done():
		t.Fatal("never accepted")
	}
	a.Wait(ctx, info.ID)
}
