package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
)

// When a session started survives a pause and a restart on both devices; it
// has an end only once it ended.
func TestTimesSurvivePauseAndRestart(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	src, _ := randomFile(t, 8<<20)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	addr := ln.Addr().String()
	dest := t.TempDir()
	rctx, stop := context.WithCancel(ctx)
	go b.Receive(rctx, ln, ReceiveOptions{Dest: dest})

	evs, off := a.Events(1024)
	defer off()
	before := time.Now()
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: addr}}})
	if err != nil {
		t.Fatal(err)
	}
	for ev := range evs {
		if ev.Kind == events.Progress {
			a.Pause(info.ID)
			break
		}
	}
	p, _ := a.Wait(ctx, info.ID)
	if p.State != StatePaused || p.StartedAt.Before(before) || !p.EndedAt.IsZero() {
		t.Fatalf("paused: %+v", p)
	}
	stop()
	a.Close()
	b.Close()
	time.Sleep(50 * time.Millisecond)

	a2, err := New(Config{StateDir: a.StateDir(), FileKeyStore: true, Chunking: small})
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Close()
	b2, err := New(Config{StateDir: b.StateDir(), FileKeyStore: true, Chunking: small})
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	if s := a2.Sessions(); len(s) != 1 || !s[0].StartedAt.Equal(p.StartedAt) {
		t.Fatalf("sender after a restart: %+v, want start %v", s, p.StartedAt)
	}
	rs := b2.Sessions()
	if len(rs) != 1 || rs[0].StartedAt.IsZero() {
		t.Fatalf("receiver after a restart: %+v", rs)
	}
	ln, err = b2.Listen(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan SessionInfo, 1)
	go func() { i, _ := b2.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest}); got <- i }()
	resumed := time.Now()
	if _, err := a2.Resume(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	f, _ := a2.Wait(ctx, info.ID)
	if f.State != StateCompleted || !f.StartedAt.Equal(p.StartedAt) || f.EndedAt.Before(resumed) {
		t.Fatalf("sender, completed: %+v", f)
	}
	if r := <-got; !r.StartedAt.Equal(rs[0].StartedAt) || r.EndedAt.Before(resumed) {
		t.Fatalf("receiver, completed: %+v", r)
	}
}

// The sending device chooses the session ID: one that isn't an ID must not
// become a path.
func TestStartFileRefusesOddIDs(t *testing.T) {
	e := newEngine(t)
	os.MkdirAll(filepath.Join(e.StateDir(), "sessions"), 0o700)
	for _, dir := range []string{"send", "receive"} {
		i := SessionInfo{ID: "../../x", Direction: dir}
		if p := e.startFile(i); p != "" {
			t.Errorf("%s: %s", dir, p)
		}
	}
}
