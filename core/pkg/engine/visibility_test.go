package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/events"

	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// A hidden device answers identity probes only from paired devices, and
// from everyone while shown for a while.
func TestHiddenProbe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, friend, stranger := newEngine(t), newEngine(t), newEngine(t)
	pair(t, friend, b)
	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	ep := transport.Endpoint{Transport: "lan", Addr: ln.Addr().String()}
	sees := func(e *Engine) bool {
		id, err := e.probe(ctx, ep)
		return err == nil && id == b.Identity().ID()
	}

	if v := b.Visibility(); v.Hidden || !v.Visible || !sees(stranger) {
		t.Fatalf("visible by default: %+v", v)
	}
	s := b.ReceiveSettings()
	s.Hidden = true
	if err := b.SetReceiveSettings(s); err != nil {
		t.Fatal(err)
	}
	if v := b.Visibility(); !v.Hidden || v.Visible {
		t.Fatalf("hidden: %+v", v)
	}
	if sees(stranger) {
		t.Fatal("a stranger sees a hidden device")
	}
	if !sees(friend) {
		t.Fatal("a paired device can't see a hidden one")
	}

	if v := b.ShowFor(time.Minute); !v.Visible || v.Until.IsZero() || !sees(stranger) {
		t.Fatalf("shown: %+v", v)
	}
	if v := b.ShowFor(0); v.Visible || sees(stranger) {
		t.Fatalf("hidden again: %+v", v)
	}
	b.ShowFor(time.Nanosecond)
	time.Sleep(time.Millisecond)
	if b.Visibility().Visible {
		t.Fatal("still visible after the time ran out")
	}
}

// Config.Hidden hides the device whatever the saved setting says.
func TestHiddenForTheRun(t *testing.T) {
	e, err := New(Config{StateDir: t.TempDir(), FileKeyStore: true, Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if v := e.Visibility(); !v.Hidden || v.Visible {
		t.Fatalf("%+v", v)
	}
}

// The local-network announcement follows visibility: it stops when hidden,
// comes back while shown, and stops again when the time runs out.
func TestAnnounceFollowsVisibility(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := newEngine(t)
	var on atomic.Int32
	e.announce = func(discovery.Announcement) (func(), error) {
		on.Add(1)
		return func() { on.Add(-1) }, nil
	}
	ln, err := e.Listen(ctx, "lan:0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	stop, err := e.Announce(ln)
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(want int32, what string) {
		t.Helper()
		for on.Load() != want && ctx.Err() == nil {
			time.Sleep(5 * time.Millisecond)
		}
		if on.Load() != want {
			t.Fatalf("%s: %d announcements", what, on.Load())
		}
	}
	waitFor(1, "visible")
	s := e.ReceiveSettings()
	s.Hidden = true
	e.SetReceiveSettings(s)
	waitFor(0, "hidden")
	e.ShowFor(200 * time.Millisecond)
	waitFor(1, "shown")
	waitFor(0, "time ran out")
	stop()
	if on.Load() != 0 {
		t.Fatal("still announced after stop")
	}
}

// Every change to visibility is published, so the tray and other clients
// follow changes made anywhere.
func TestVisibilityEvents(t *testing.T) {
	e := newEngine(t)
	evs, stop := e.Events(8)
	defer stop()
	next := func(what string) {
		t.Helper()
		select {
		case ev := <-evs:
			if ev.Kind != events.Visibility {
				t.Fatalf("%s: got %q", what, ev.Kind)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: no visibility event", what)
		}
	}
	s := e.ReceiveSettings()
	s.Hidden = true
	e.SetReceiveSettings(s)
	next("hidden")
	e.ShowFor(time.Minute)
	next("shown for a while")
}
