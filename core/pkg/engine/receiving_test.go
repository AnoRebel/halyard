package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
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
