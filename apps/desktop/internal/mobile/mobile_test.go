//go:build unix

package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/apps/desktop/internal/notify"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
)

// java stands in for HalyardBridge.
type java struct {
	mu    sync.Mutex
	asked []string // ops
	last  map[string]any
	raw   string
	reply func(op string, req map[string]any) (string, error)
}

func (j *java) call(s string) (string, error) {
	var req map[string]any
	if err := json.Unmarshal([]byte(s), &req); err != nil {
		return "", err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	op := req["op"].(string)
	j.asked, j.last, j.raw = append(j.asked, op), req, s
	if j.reply == nil {
		return "{}", nil
	}
	return j.reply(op, req)
}

func (j *java) ops() []string { j.mu.Lock(); defer j.mu.Unlock(); return slices.Clone(j.asked) }

func TestOpenKeepsTheDocumentOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	os.WriteFile(p, []byte("sail"), 0o600)
	j := &java{reply: func(string, map[string]any) (string, error) {
		f, err := os.Open(p)
		if err != nil {
			return "", err
		}
		fd, err := dup(f) // detached: ours to close
		f.Close()
		b, _ := json.Marshal(map[string]any{"fd": fd.Fd()})
		keep = append(keep, fd)
		return string(b), err
	}}
	d := New(j.call)
	for range 3 {
		f, err := d.Open("content://x/1")
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 4)
		if _, err := f.ReadAt(b, 0); err != nil || string(b) != "sail" {
			t.Fatalf("%q %v", b, err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if len(j.ops()) != 1 {
		t.Fatalf("asked Android %d times to open one document", len(j.ops()))
	}
}

// keep stops the garbage collector closing descriptors handed to a Device.
var keep []*os.File

func TestOpenRefused(t *testing.T) {
	d := New(func(string) (string, error) { return "", errors.New("Permission Denial") })
	var pe *os.PathError
	if _, err := d.Open("content://x/1"); !errors.As(err, &pe) {
		t.Fatalf("got %v", err)
	}
}

func TestPick(t *testing.T) {
	j := &java{}
	d := New(j.call)
	first := make(chan []string, 1)
	go func() { p, _ := d.Pick(); first <- p }()
	for len(j.ops()) == 0 {
		time.Sleep(time.Millisecond)
	}
	second := make(chan []string, 1)
	go func() { p, _ := d.Pick(); second <- p }()
	if p := <-first; p != nil { // replaced by the second
		t.Fatalf("first pick got %v", p)
	}
	for len(j.ops()) < 2 {
		time.Sleep(time.Millisecond)
	}
	d.OnPicked(map[string]any{"files": []any{
		map[string]any{"uri": "content://m/5", "name": "a #1 ⛵.jpg"},
		map[string]any{"uri": "file:///data/data/net.anorebel.halyard/files/device.key", "name": "x"},
	}})
	if p := <-second; !slices.Equal(p, []string{"content://m/5#a%20%231%20%E2%9B%B5.jpg"}) {
		t.Fatalf("picked %v", p)
	}
	d.OnPicked(nil) // nothing waits: dropped
}

func TestIntentsAndNotify(t *testing.T) {
	j := &java{reply: func(op string, _ map[string]any) (string, error) {
		return Reply(`{"value":{"intents":[{"link":"halyard://pair?t=x"},{"files":[{"uri":"content://m/5","name":"\ud83d\ude80.txt"}]},{"text":"hi"},{"session":"s1"}]}}`)
	}}
	d := New(j.call)
	in, err := d.Intents()
	if err != nil || len(in) != 4 || in[0].Link == "" || in[2].Text != "hi" || in[3].Session != "s1" {
		t.Fatalf("%+v %v", in, err)
	}
	if !slices.Equal(in[1].Sources, []string{"content://m/5#%F0%9F%9A%80.txt"}) {
		t.Fatalf("sources %v", in[1].Sources)
	}
	d.Notify(notify.Notice{Title: "Received from ⛵🚀", Session: "s1"})
	if j.last["title"] != "Received from ⛵🚀" {
		t.Fatalf("title arrived as %q", j.last["title"])
	}
	for _, r := range j.raw {
		if r > 0x7e {
			t.Fatalf("request is not ASCII: %s", j.raw)
		}
	}
	if _, err := Reply(`{"error":"no"}`); err == nil || err.Error() != "no" {
		t.Fatal(err)
	}
	if _, err := Reply(`{}`); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
}

type fakeCore struct {
	mu    sync.Mutex
	state string
	evs   chan events.Event
}

func (c *fakeCore) Events(context.Context) (<-chan events.Event, error) { return c.evs, nil }
func (c *fakeCore) Sessions(context.Context) ([]engine.SessionInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return []engine.SessionInfo{{ID: "s", State: c.state}}, nil
}
func (c *fakeCore) to(state, kind string) {
	c.mu.Lock()
	c.state = state
	c.mu.Unlock()
	c.evs <- events.Event{Kind: kind, Session: "s"}
	c.settle()
}

// settle returns once the events before it were handled.
func (c *fakeCore) settle() { c.evs <- events.Event{} }

func TestKeepRunning(t *testing.T) {
	j := &java{}
	c := &fakeCore{state: engine.StatePaused, evs: make(chan events.Event)}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { New(j.call).KeepRunning(ctx, c); close(done) }()
	c.to(engine.StateRunning, events.Started)
	c.to(engine.StateRunning, events.Progress)
	c.to(engine.StatePaused, events.Paused) // lost the connection: keeps going
	c.to(engine.StateRunning, events.Started)
	c.to(engine.StateCompleted, events.Completed)
	c.to(engine.StateRunning, events.Progress)
	stop()
	close(c.evs)
	<-done
	// on, off, on again, and off when the app ends.
	if ops := j.ops(); len(ops) != 4 || j.last["on"] != false {
		t.Fatalf("asked %v, last %v", ops, j.last)
	}
}

// After the connection is lost the service stays for a while, then stops.
func TestKeepRunningGrace(t *testing.T) {
	defer func(g time.Duration) { lostGrace = g }(lostGrace)
	lostGrace = 50 * time.Millisecond
	j := &java{}
	c := &fakeCore{state: engine.StateRunning, evs: make(chan events.Event)}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { New(j.call).KeepRunning(ctx, c); close(done) }()
	c.settle()
	c.to(engine.StatePaused, events.Paused)
	if n := len(j.ops()); n != 1 {
		t.Fatalf("stopped at once: %v", j.ops())
	}
	for i := 0; len(j.ops()) < 2; i++ {
		if i > 400 {
			t.Fatal("never stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	close(c.evs)
	<-done
	if n := len(j.ops()); n != 2 {
		t.Fatalf("asked %v", j.ops())
	}
}

func TestBackground(t *testing.T) {
	j := &java{reply: func(op string, args map[string]any) (string, error) {
		if op == "battery" {
			return Reply(`{"value":{"allowed":false}}`)
		}
		return Reply(`{"value":{}}`)
	}}
	b := NewBackground(New(j.call))
	if ok, err := b.Allowed(); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := b.Ask(); err != nil || j.last["screen"] != "battery" {
		t.Fatal(err, j.last)
	}
	if err := b.OpenSettings(); err != nil || j.last["screen"] != "app" {
		t.Fatal(err, j.last)
	}
	off := NewBackground(nil) // not on Android
	if ok, err := off.Allowed(); !ok || err != nil || off.Ask() == nil {
		t.Fatal(ok, err)
	}
}
