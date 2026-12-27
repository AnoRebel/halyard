//go:build unix

package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestPickFolder(t *testing.T) {
	const tree = "content://com.android.externalstorage.documents/tree/"
	for uri, want := range map[string]string{
		tree + "primary%3ADCIM%2FCamera":                              "/storage/emulated/0/DCIM/Camera",
		tree + "primary%3AMy%20%E2%9B%B5%3A1":                         "/storage/emulated/0/My ⛵:1",
		tree + "primary%3A":                                           "/storage/emulated/0",
		tree + "home%3AWork":                                          "/storage/emulated/0/Documents/Work",
		tree + "12AB-34CD%3AMusic":                                    "/storage/12AB-34CD/Music",
		tree + "primary%3A..%2F..%2Fdata":                             "",
		tree + "primary%3A%2Fdata":                                    "",
		tree + "..%3Adata":                                            "",
		tree + "primary":                                              "",
		"content://com.google.android.apps.docs.storage/tree/acc%3D1": "",
		"file:///storage/emulated/0/DCIM":                             "",
	} {
		got, err := FolderPath(uri)
		if got != want || (want == "") != errors.Is(err, ErrNotOnPhone) {
			t.Errorf("%s: got %q, %v; want %q", uri, got, err, want)
		}
	}

	j := &java{}
	d := New(j.call)
	got := make(chan string, 1)
	pick := func() { p, _ := d.PickFolder(); got <- p }
	go pick()
	for len(j.ops()) == 0 {
		time.Sleep(time.Millisecond)
	}
	d.OnFolder(map[string]any{"uri": tree + "primary%3APictures"})
	if p := <-got; p != "/storage/emulated/0/Pictures" {
		t.Fatalf("picked %q", p)
	}
	go pick()
	for len(j.ops()) < 2 {
		time.Sleep(time.Millisecond)
	}
	d.OnFolder(map[string]any{"uri": ""}) // cancelled
	if p := <-got; p != "" {
		t.Fatalf("cancelled, but got %q", p)
	}
	d.OnFolder(nil) // nothing waits: dropped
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
	return []engine.SessionInfo{{ID: "s", State: c.state, Direction: "send"}}, nil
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
	// on, paused, running, off, on again, and off when the app ends.
	if ops := j.ops(); len(ops) != 6 || j.last["on"] != false {
		t.Fatalf("asked %v, last %v", ops, j.last)
	}
}

// After the connection is lost the service stays for a while, then stops.
func TestKeepRunningGrace(t *testing.T) {
	defer func(g, r time.Duration) { lostGrace, refresh = g, r }(lostGrace, refresh)
	lostGrace, refresh = 50*time.Millisecond, 5*time.Millisecond
	j := &java{}
	c := &fakeCore{state: engine.StateRunning, evs: make(chan events.Event)}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { New(j.call).KeepRunning(ctx, c); close(done) }()
	c.settle()
	c.to(engine.StatePaused, events.Paused)
	if n := len(j.ops()); n != 2 { // on, then shown as paused
		t.Fatalf("stopped at once: %v", j.ops())
	}
	for i := 0; len(j.ops()) < 3; i++ {
		if i > 400 {
			t.Fatal("never stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	close(c.evs)
	<-done
	if n := len(j.ops()); n != 3 {
		t.Fatalf("asked %v", j.ops())
	}
}

func TestSummary(t *testing.T) {
	phone := []engine.PeerState{{Name: "phone", Bytes: 50_000_000}}
	send := engine.SessionInfo{ID: "a", Direction: "send", State: engine.StateRunning, TotalBytes: 200_000_000, Peers: phone, BytesPerSecond: 621_600, ETASeconds: 361}
	paused, receive, stopped := send, send, send
	paused.State = engine.StatePaused
	receive.ID, receive.Direction = "b", "receive"
	stopped.Direction, stopped.State = "receive", engine.StatePaused
	for _, c := range []struct {
		name, want string
		list       []engine.SessionInfo
	}{
		{"sending", "Sending to phone|50.0 MB of 200.0 MB, 621.6 KB/s, 7 min left|25|a|Pause Cancel", []engine.SessionInfo{send}},
		{"paused", "Sending to phone|Paused|25|a|Resume Cancel", []engine.SessionInfo{paused}},
		{"receiving can't be paused", "Receiving from phone|50.0 MB of 200.0 MB, 621.6 KB/s, 7 min left|25|b|Cancel", []engine.SessionInfo{receive}},
		{"interrupted receive", "Receiving from phone|Paused. It goes on when the other device sends again.|25|a|Cancel", []engine.SessionInfo{stopped}},
		{"several: only the sent one pauses", "2 transfers|100.0 MB of 400.0 MB, 1.2 MB/s, 7 min left|25|a|Pause all", []engine.SessionInfo{send, receive}},
	} {
		l := Summary(c.list)
		var labels []string
		for _, a := range l.Actions {
			labels = append(labels, a.Label)
		}
		if got := fmt.Sprintf("%s|%s|%d|%s|%s", l.Title, l.Text, l.Percent, l.Session, strings.Join(labels, " ")); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

type controls []string

func (c *controls) Pause(_ context.Context, id string) (engine.SessionInfo, error) {
	*c = append(*c, "pause "+id)
	return engine.SessionInfo{}, errors.New("over")
}
func (c *controls) Resume(_ context.Context, id string) (engine.SessionInfo, error) {
	*c = append(*c, "resume "+id)
	return engine.SessionInfo{}, nil
}
func (c *controls) Answer(_ context.Context, id string, ok bool) error {
	*c = append(*c, fmt.Sprint("answer ", id, " ", ok))
	return nil
}

func TestAct(t *testing.T) {
	var c controls
	for _, a := range [][2]string{{"pause", "a,b"}, {"resume", "a"}, {"retry", "b"}, {"accept", "c"}, {"decline", "d"}, {"cancel", "e"}, {"nonsense", "f"}} {
		Act(context.Background(), &c, map[string]any{"do": a[0], "session": a[1]})
	}
	if got := strings.Join(c, ", "); got != "pause a, pause b, resume a, resume b, answer c true, answer d false" {
		t.Fatal(got)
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
	if _, err := b.Lock(); err != nil || j.last["op"] != "lock" || j.last["on"] != nil {
		t.Fatal(err, j.last) // only reads it
	}
	if _, err := b.SetLock(false); err != nil || j.last["on"] != false {
		t.Fatal(err, j.last)
	}
	off := NewBackground(nil) // not on Android
	if _, err := off.SetLock(true); err == nil {
		t.Fatal("locked a computer")
	}
	if ok, err := off.Allowed(); !ok || err != nil || off.Ask() == nil {
		t.Fatal(ok, err)
	}
}
