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
	"path/filepath"
	"regexp"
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
	EventFolder = "halyard:folder" // the folder picker closed; data is for OnFolder
	EventIntent = "halyard:intent" // something was opened with Halyard: call Intents
	EventAction = "halyard:action" // a button on a notification; data is for Act
)

// Device talks to the Java side.
type Device struct {
	call func(request string) (reply string, err error)

	mu     sync.Mutex
	files  map[string]*kept
	picked chan []string
	folder chan string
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

// PickFolder opens the system's folder picker and waits for the choice, as a
// path; empty when cancelled, or when it is opened again meanwhile. Reading the
// folder needs Background.FilesAllowed.
func (d *Device) PickFolder() (string, error) {
	ch := make(chan string, 1)
	d.mu.Lock()
	if d.folder != nil {
		close(d.folder)
	}
	d.folder = ch
	d.mu.Unlock()
	if err := d.do("folder", nil, nil); err != nil {
		d.mu.Lock()
		if d.folder == ch {
			d.folder = nil
		}
		d.mu.Unlock()
		return "", err
	}
	uri := <-ch
	if uri == "" {
		return "", nil
	}
	return FolderPath(uri)
}

// OnFolder takes EventFolder's data.
func (d *Device) OnFolder(data any) {
	var p struct{ URI string }
	if err := decode(data, &p); err != nil {
		log.Printf("picked folder: %v", err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.folder != nil {
		d.folder <- p.URI
		d.folder = nil
	}
}

// ErrNotOnPhone is for folders without a path, such as a cloud app's.
var ErrNotOnPhone = errors.New("this folder isn't stored on the phone itself, so Halyard can't use it")

var sdCard = regexp.MustCompile(`^[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}$`)

// FolderPath is the path of a folder the system's picker returned, a tree
// document such as …externalstorage.documents/tree/primary%3ADCIM%2FCamera.
func FolderPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "content" || u.Host != "com.android.externalstorage.documents" {
		return "", ErrNotOnPhone
	}
	id, ok := strings.CutPrefix(u.EscapedPath(), "/tree/")
	if !ok {
		return "", ErrNotOnPhone
	}
	if id, err = url.PathUnescape(id); err != nil {
		return "", ErrNotOnPhone
	}
	volume, rel, ok := strings.Cut(id, ":")
	var root string
	switch {
	case !ok:
		return "", ErrNotOnPhone
	case volume == "primary":
		root = "/storage/emulated/0"
	case volume == "home":
		root = "/storage/emulated/0/Documents"
	case sdCard.MatchString(volume):
		root = "/storage/" + volume
	default:
		return "", ErrNotOnPhone
	}
	if rel != "" && !filepath.IsLocal(rel) {
		return "", ErrNotOnPhone
	}
	return filepath.Join(root, rel), nil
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
	Do      string   `json:"do"` // the button pressed on its notification, if any
	Files   []Doc    `json:"files"`
	Text    string   `json:"text"`
	To      string   `json:"to"` // the device chosen in the share menu, if any
	Sources []string `json:"-"`  // Files, as paths to send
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
	args := map[string]any{"title": n.Title, "body": n.Body, "session": n.Session, "folder": n.Folder}
	if len(n.Actions) > 0 {
		args["actions"] = n.Actions
	}
	if err := d.do("notify", args, nil); err != nil {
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

// refresh is how often the running notification shows new numbers.
var refresh = time.Second

// KeepRunning asks Android to keep the app going (a foreground service, whose
// notification shows the transfers) while a transfer runs, and for lostGrace
// after one was interrupted, until ctx is done.
func (d *Device) KeepRunning(ctx context.Context, c Core) {
	var mu sync.Mutex // check runs from events and from the timer
	on, over := false, false
	var refused, lastRun time.Time
	ran := map[string]bool{} // seen running since the service started
	shown := ""              // the notification as it is now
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
		var live []engine.SessionInfo
		for _, s := range list {
			switch s.State {
			case engine.StateRunning, engine.StateQueued:
				running, ran[s.ID] = true, true
			case engine.StatePaused, engine.StateWaiting:
				if !ran[s.ID] {
					continue // from an earlier run
				}
				lost = true
			default:
				continue
			}
			live = append(live, s)
		}
		if later != nil {
			later.Stop()
		}
		if running {
			lastRun = time.Now()
		}
		want := running || on && lost && time.Since(lastRun) < lostGrace
		if want {
			later = time.AfterFunc(refresh, check)
		}
		args := map[string]any{"on": want}
		if want {
			args["live"] = Summary(live)
		}
		now := asciiJSON(args)
		if on == want && (!on || now == shown) {
			return
		}
		if err := d.do("work", args, nil); err != nil {
			log.Printf("keep running: %v", err)
			later.Stop() // events ask again, after retryWork
			on, refused = false, time.Now()
			return
		}
		shown = now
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

// Live is what the running notification shows.
type Live struct {
	Title   string          `json:"title"`
	Text    string          `json:"text"`
	Percent int             `json:"percent"` // -1 when not known
	Session string          `json:"session"` // what its buttons act on: IDs, comma-separated
	Actions []notify.Action `json:"actions"`
}

// Summary describes the transfers going on. Only the sending side can pause
// one and go on: a paused receive waits for the sender.
func Summary(list []engine.SessionInfo) Live {
	l := Live{Percent: -1, Actions: []notify.Action{}}
	var done, total int64
	var speed float64
	var eta int64
	running := 0
	var pause, resume, all []string
	for _, s := range list {
		all = append(all, s.ID)
		total += s.TotalBytes * int64(len(s.Peers))
		for _, p := range s.Peers {
			done += p.Bytes
		}
		switch {
		case s.State == engine.StateRunning:
			running++
			speed += s.BytesPerSecond
			eta = max(eta, s.ETASeconds)
			if s.Direction == "send" {
				pause = append(pause, s.ID)
			}
		case s.State == engine.StateQueued && s.Direction == "send":
			pause = append([]string{s.ID}, pause...) // first: pausing a running one would start it
		case s.State == engine.StatePaused && s.Direction == "send":
			resume = append(resume, s.ID)
		}
	}
	if total > 0 {
		l.Percent = int(min(100, done*100/total))
	}

	one := len(list) == 1
	l.Session = strings.Join(all, ",")
	switch {
	case one && list[0].Direction == "receive":
		l.Title = "Receiving from " + notify.Names(list[0].Peers)
	case one:
		l.Title = "Sending to " + notify.Names(list[0].Peers)
	default:
		l.Title = fmt.Sprintf("%d transfers", len(list))
	}
	switch {
	case running > 0:
		var parts []string
		if total > 0 {
			parts = append(parts, notify.Size(done)+" of "+notify.Size(total))
		}
		if speed > 0 {
			parts = append(parts, notify.Size(int64(speed))+"/s")
		}
		if eta > 0 {
			parts = append(parts, timeLeft(eta))
		}
		l.Text = strings.Join(parts, ", ")
	case len(pause) > 0 || list[0].State == engine.StateQueued:
		l.Text = "Waiting for its turn"
	case one && list[0].State == engine.StateWaiting:
		l.Text = "Waiting for the other device"
	case one && list[0].Direction == "receive":
		l.Text = "Paused. It goes on when the other device sends again."
	default:
		l.Text = "Paused"
	}

	// The buttons act on exactly the transfers they were shown for.
	switch {
	case len(pause) > 0:
		l.Session = strings.Join(pause, ",")
		l.Actions = append(l.Actions, notify.Action{Do: notify.DoPause, Label: label(len(list), "Pause")})
	case len(resume) > 0:
		l.Session = strings.Join(resume, ",")
		l.Actions = append(l.Actions, notify.Action{Do: notify.DoResume, Label: label(len(list), "Resume")})
	}
	if one {
		l.Actions = append(l.Actions, notify.Action{Do: notify.DoCancel, Label: "Cancel"})
	}
	return l
}

func label(n int, verb string) string {
	if n > 1 {
		return verb + " all"
	}
	return verb
}

func timeLeft(seconds int64) string {
	m := (seconds + 59) / 60
	switch {
	case seconds < 60:
		return "less than a minute left"
	case m < 60:
		return fmt.Sprintf("%d min left", m)
	}
	return fmt.Sprintf("%d h %d min left", m/60, m%60)
}

// Controls is what a notification's buttons use.
type Controls interface {
	Pause(ctx context.Context, id string) (engine.SessionInfo, error)
	Resume(ctx context.Context, id string) (engine.SessionInfo, error)
	Answer(ctx context.Context, session string, accept bool) error
}

// Act does what a notification's button asks: EventAction's data.
func Act(ctx context.Context, c Controls, data any) {
	var a struct{ Do, Session string }
	if err := decode(data, &a); err != nil {
		log.Printf("notification button: %v", err)
		return
	}
	for _, id := range strings.Split(a.Session, ",") {
		var err error
		switch a.Do {
		case notify.DoPause:
			_, err = c.Pause(ctx, id)
		case notify.DoResume, notify.DoRetry:
			_, err = c.Resume(ctx, id)
		case notify.DoAccept, notify.DoDecline:
			err = c.Answer(ctx, id, a.Do == notify.DoAccept)
		}
		if err != nil { // over, or answered, meanwhile
			log.Printf("notification button: %v", err)
		}
	}
}

// Background is the window's side of Android: whether Halyard may keep going
// in the background or use other folders and the screens to allow it, quick send as a panel over
// other apps, and the share menu.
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

// FilesAllowed reports whether Halyard may use folders outside its own
// downloads. Always true off Android.
func (b *Background) FilesAllowed() (bool, error) {
	if b.d == nil {
		return true, nil
	}
	var r struct{ Allowed bool }
	err := b.d.do("files", nil, &r)
	return r.Allowed, err
}

// AskFiles shows Android's switch for it; the answer is FilesAllowed's.
func (b *Background) AskFiles() error { return b.open("files") }

// OpenSettings shows Android's page about Halyard, where some phones keep
// background settings of their own.
func (b *Background) OpenSettings() error { return b.open("app") }

// Lock is the app lock: whether it is on, and whether it can be (the phone
// needs a PIN, pattern or password of its own).
type Lock struct {
	On       bool `json:"on"`
	Possible bool `json:"possible"`
}

// Lock reads the app lock (HalyardLock.java).
func (b *Background) Lock() (Lock, error) { return b.lock(nil) }

// SetLock turns it on or off, once the phone's owner has confirmed that on
// Android's own prompt; it waits for that. Refused, the lock stays as it was.
func (b *Background) SetLock(on bool) (Lock, error) { return b.lock(map[string]any{"on": on}) }

func (b *Background) lock(args map[string]any) (l Lock, err error) {
	if b.d == nil {
		return l, errors.ErrUnsupported
	}
	err = b.d.do("lock", args, &l)
	return l, err
}

// Panel makes the window see-through, for quick send as a panel over the app
// it was opened from, or solid again. It returns the height of the navigation
// bar at the bottom, which the page then has to leave free itself, and an
// error where the phone can't.
func (b *Background) Panel(on bool) (int, error) {
	if b.d == nil {
		return 0, errors.ErrUnsupported
	}
	var r struct{ Bar int }
	err := b.d.do("panel", map[string]any{"on": on}, &r)
	return r.Bar, err
}

// Leave puts Halyard behind the app it was opened from; it goes on running.
func (b *Background) Leave() error {
	if b.d == nil {
		return errors.ErrUnsupported
	}
	return b.d.do("leave", nil, nil)
}

// Target is a paired device in Android's share menu.
type Target struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Targets puts devices in Android's share menu, in place of those before.
func (b *Background) Targets(devices []Target) error {
	if b.d == nil {
		return errors.ErrUnsupported
	}
	return b.d.do("targets", map[string]any{"devices": devices}, nil)
}

func (b *Background) open(screen string) error {
	if b.d == nil {
		return errors.ErrUnsupported
	}
	return b.d.do("settings", map[string]any{"screen": screen}, nil)
}

// Source names the app that installed Halyard ("" when Android doesn't
// know, as with a computer), and whether that app calls itself a store.
func (d *Device) Source() (installer string, store bool, err error) {
	var r struct {
		Installer string
		Store     bool
	}
	err = d.do("source", nil, &r)
	return r.Installer, r.Store, err
}

// Install shows Android's installer for the APK at path, which must be in
// UpdateDir. The user decides there; Halyard ends if it goes ahead.
func (d *Device) Install(path string) error {
	return d.do("install", map[string]any{"path": path}, nil)
}

// UpdateDir is the one folder of the app's own that Android's installer may
// read (res/xml/update.xml). state is Halyard's state folder.
func UpdateDir(state string) string { return filepath.Join(state, "update") }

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
