// Package mobile is the app's side of what only Android's own API can do:
// opening documents other apps share, picking files, notifications, and
// keeping a transfer running in the background. The other side is
// HalyardBridge.java (build/android); docs/developer-guide/android describes
// the messages between them.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/AnoRebel/halyard/apps/desktop/internal/notify"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
)

// Events the Java side sends.
const (
	EventPicked = "halyard:picked" // the file picker closed; data is Picked
	EventIntent = "halyard:intent" // something was opened with Halyard: call Intents
)

// Device talks to the Java side.
type Device struct {
	call func(request string) (reply string, err error)

	mu     sync.Mutex
	files  map[string]*kept
	picked chan []string
}

// kept is an open document. A session reads one chunk at a time, and asking
// Android to open the document for each would be slow, so it stays open
// until it hasn't been used for keepOpen.
type kept struct {
	f     *os.File
	close *time.Timer
}

const keepOpen = time.Minute

// New returns a Device that sends its requests through call: JSON in, JSON
// out, both ASCII only (Java and C disagree on how to encode the rest).
func New(call func(string) (string, error)) *Device {
	return &Device{call: call, files: map[string]*kept{}}
}

func (d *Device) do(op string, args map[string]any, out any) error {
	if args == nil {
		args = map[string]any{}
	}
	args["op"] = op
	reply, err := d.call(asciiJSON(args))
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(reply), out); err != nil {
		return fmt.Errorf("android %s: %w", op, err)
	}
	return nil
}

// asciiJSON marshals v with everything beyond ASCII escaped.
func asciiJSON(v any) string {
	b, _ := json.Marshal(v)
	var sb strings.Builder
	for _, r := range string(b) {
		if r < 0x80 {
			sb.WriteRune(r)
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&sb, `\u%04x`, u)
		}
	}
	return sb.String()
}

// Doc is a document another app shared or the user picked.
type Doc struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// source is the document as a path to send (transfer.Opener).
func (d Doc) source() string {
	uri, _, _ := strings.Cut(d.URI, "#")
	return uri + "#" + url.PathEscape(d.Name)
}

func sources(ds []Doc) []string {
	var out []string
	for _, d := range ds {
		if strings.HasPrefix(d.URI, "content://") { // never a path into the app's own files
			out = append(out, d.source())
		}
	}
	return out
}

// Open opens a content:// document. Opens of the same document share one
// offset: read by position.
func (d *Device) Open(uri string) (*os.File, error) {
	d.mu.Lock()
	k := d.files[uri]
	d.mu.Unlock()
	if k == nil {
		var r struct{ FD int }
		if err := d.do("open", map[string]any{"uri": uri}, &r); err != nil {
			return nil, &os.PathError{Op: "open", Path: uri, Err: err}
		}
		if r.FD <= 0 {
			return nil, &os.PathError{Op: "open", Path: uri, Err: os.ErrInvalid}
		}
		k = &kept{f: os.NewFile(uintptr(r.FD), uri)}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if have := d.files[uri]; have != nil && have != k {
		k.f.Close() // another reader opened it meanwhile
		k = have
	}
	out, err := dup(k.f)
	if err != nil {
		if d.files[uri] == nil {
			k.f.Close()
		}
		return nil, &os.PathError{Op: "open", Path: uri, Err: err}
	}
	if d.files[uri] == k {
		k.close.Reset(keepOpen)
		return out, nil
	}
	d.files[uri] = k
	k.close = time.AfterFunc(keepOpen, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.files[uri] == k {
			delete(d.files, uri)
			k.f.Close()
		}
	})
	return out, nil
}

// Picked is what EventPicked carries.
type Picked struct {
	Files []Doc `json:"files"`
}

// Pick opens the system's file picker and waits for the choice; empty when
// cancelled, or when it is opened again meanwhile.
func (d *Device) Pick() ([]string, error) {
	ch := make(chan []string, 1)
	d.mu.Lock()
	if d.picked != nil {
		close(d.picked)
	}
	d.picked = ch
	d.mu.Unlock()
	if err := d.do("pick", nil, nil); err != nil {
		d.mu.Lock()
		if d.picked == ch {
			d.picked = nil
		}
		d.mu.Unlock()
		return nil, err
	}
	return <-ch, nil
}

// OnPicked takes EventPicked's data.
func (d *Device) OnPicked(data any) {
	var p Picked
	if err := decode(data, &p); err != nil {
		log.Printf("picked files: %v", err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.picked != nil {
		d.picked <- sources(p.Files)
		d.picked = nil
	}
}

func decode(data, out any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Opened is something Halyard was opened with: a link, a session's
// notification, or what another app shares (files, or else text).
type Opened struct {
	Link    string   `json:"link"`
	Session string   `json:"session"`
	Files   []Doc    `json:"files"`
	Text    string   `json:"text"`
	Sources []string `json:"-"` // Files, as paths to send
}

// Intents returns what Halyard was opened with since the last call.
func (d *Device) Intents() ([]Opened, error) {
	var r struct{ Intents []Opened }
	if err := d.do("intents", nil, &r); err != nil {
		return nil, err
	}
	for i := range r.Intents {
		r.Intents[i].Sources = sources(r.Intents[i].Files)
	}
	return r.Intents, nil
}

// Notify shows n; opening it is an Opened with its Session.
func (d *Device) Notify(n notify.Notice) {
	if err := d.do("notify", map[string]any{"title": n.Title, "body": n.Body, "session": n.Session}, nil); err != nil {
		log.Printf("notification: %v", err)
	}
}

// Core is what KeepRunning follows.
type Core interface {
	Events(ctx context.Context) (<-chan events.Event, error)
	Sessions(ctx context.Context) ([]engine.SessionInfo, error)
}

// retryWork is how long to wait after Android refused (it does while the app
// is in the background) before asking again.
const retryWork = 5 * time.Second

// lostGrace is how long the app keeps going after a transfer lost its
// connection, so the other side can pick it up again: without the service,
// some phones close the app within a minute.
var lostGrace = 5 * time.Minute

// KeepRunning asks Android to keep the app going (a foreground service, with
// its notification) while a transfer runs, and for lostGrace after one was
// interrupted, until ctx is done.
func (d *Device) KeepRunning(ctx context.Context, c Core) {
	var mu sync.Mutex // check runs from events and from the timer
	on, over := false, false
	var refused, lastRun time.Time
	ran := map[string]bool{} // seen running since the service started
	var later *time.Timer
	var check func()
	check = func() {
		mu.Lock()
		defer mu.Unlock()
		if over || time.Since(refused) < retryWork {
			return
		}
		list, err := c.Sessions(ctx)
		if err != nil {
			return
		}
		running, lost := false, false
		for _, s := range list {
			switch s.State {
			case engine.StateRunning:
				running, ran[s.ID] = true, true
			case engine.StatePaused, engine.StateWaiting:
				lost = lost || ran[s.ID]
			}
		}
		if later != nil {
			later.Stop()
		}
		if running {
			lastRun = time.Now()
		}
		left := lostGrace - time.Since(lastRun)
		want := running || on && lost && left > 0
		if want && !running {
			later = time.AfterFunc(left, check)
		}
		if on == want {
			return
		}
		if err := d.do("work", map[string]any{"on": want}, nil); err != nil {
			log.Printf("keep running: %v", err)
			refused = time.Now()
			return
		}
		if on = want; !on {
			clear(ran)
		}
	}
	check()
	notify.Follow(ctx, c, func(ev events.Event) {
		mu.Lock()
		quiet := on && ev.Kind == events.Progress
		mu.Unlock()
		// A session's first progress may be the first sign of it.
		if ev.Session != "" && !quiet {
			check()
		}
	})
	mu.Lock()
	defer mu.Unlock()
	over = true
	if later != nil {
		later.Stop()
	}
	if on {
		d.do("work", map[string]any{"on": false}, nil)
	}
}

// Background is the window's side of Android's battery settings: whether
// Halyard may keep going in the background, and the screens to allow it.
type Background struct{ d *Device }

// NewBackground returns the service; d is nil where the app isn't on Android.
func NewBackground(d *Device) *Background { return &Background{d} }

// Allowed reports whether Android leaves Halyard out of its battery saving.
// Always true off Android, where there is nothing to allow.
func (b *Background) Allowed() (bool, error) {
	if b.d == nil {
		return true, nil
	}
	var r struct{ Allowed bool }
	err := b.d.do("battery", nil, &r)
	return r.Allowed, err
}

// Ask shows Android's own question; the answer is Allowed's, once the window
// is in front again.
func (b *Background) Ask() error { return b.open("battery") }

// OpenSettings shows Android's page about Halyard, where some phones keep
// background settings of their own.
func (b *Background) OpenSettings() error { return b.open("app") }

func (b *Background) open(screen string) error {
	if b.d == nil {
		return errors.ErrUnsupported
	}
	return b.d.do("settings", map[string]any{"screen": screen}, nil)
}

// Reply unwraps what the Java side answered: {"value": …} or {"error": …}.
func Reply(s string) (string, error) {
	var r struct {
		Value json.RawMessage
		Error string
	}
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		return "", fmt.Errorf("android: %w", err)
	}
	if r.Error != "" {
		return "", errors.New(r.Error)
	}
	if len(r.Value) == 0 {
		return "", io.ErrUnexpectedEOF
	}
	return string(r.Value), nil
}
