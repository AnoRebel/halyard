// Package notify turns session events into desktop notifications: received,
// sent (every recipient done), failed or needs attention, and incoming
// transfers waiting for an answer, each once per session, all silenced while
// Do not disturb is on.
//
// ponytail: English-only native strings; have the window pass translated
// strings in when a second locale ships.
package notify

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
)

// Notice is one notification; Session lets its action open that transfer.
type Notice struct {
	Title   string
	Body    string
	Session string
	Actions []Action
	Folder  string // where the received files are, for DoFolder
}

// Action is a button on a notification. Only Android shows them so far.
type Action struct {
	Do    string `json:"do"`
	Label string `json:"label"`
}

// What a button does.
const (
	DoPause   = "pause"
	DoResume  = "resume"
	DoCancel  = "cancel" // opens Halyard, which asks first: cancelling deletes what arrived
	DoRetry   = "retry"  // opens Halyard and sends again
	DoFolder  = "folder"
	DoAccept  = "accept"
	DoChoose  = "choose" // opens Halyard at the list of files
	DoDecline = "decline"
)

// Decide says whether the session, as it stands after ev, deserves a
// notification. Only a finished session does: per-recipient events of a
// session still running wait for the last one.
func Decide(ev events.Event, s engine.SessionInfo) (Notice, bool) {
	switch ev.Kind {
	case events.Requested:
		if s.State != engine.StateAsking {
			return Notice{}, false // already answered
		}
		n := Notice{Session: s.ID, Title: Names(s.Peers) + " wants to send you " + Size(s.TotalBytes), Body: "Open Halyard to accept or decline."}
		n.Actions = []Action{{DoAccept, "Accept"}}
		if choosable(s) {
			n.Actions = append(n.Actions, Action{DoChoose, "Choose files"})
		}
		n.Actions = append(n.Actions, Action{DoDecline, "Decline"})
		return n, true
	case events.Completed, events.Partial, events.Failed, events.Declined:
	default:
		return Notice{}, false // started, progress, paused (the user paused it)
	}
	if s.State == engine.StateRunning || s.State == "" {
		return Notice{}, false
	}
	if s.Direction == "receive" && s.State == engine.StateDeclined {
		return Notice{}, false // this device declined it: nothing to tell
	}
	n := Notice{Session: s.ID}
	who := Names(s.Peers)
	switch {
	case s.Direction == "receive" && (s.State == engine.StateCompleted || s.State == engine.StatePartial):
		n.Title = "Received from " + who
		n.Body = what(s)
		if len(s.Paths) > 0 {
			n.Folder, n.Actions = filepath.Dir(s.Paths[0]), []Action{{DoFolder, "Open folder"}}
		}
	case s.Direction == "receive":
		n.Title = "Receiving from " + who + " stopped"
		n.Body = "Open Halyard to see why." // the session's error is worded for the CLI
	case s.State == engine.StateCompleted:
		n.Title = "Sent to " + who
		n.Body = Size(s.TotalBytes)
		if s.Text != nil {
			n.Body = firstLine(s.Text.Data, "Text")
		}
	case s.State == engine.StatePartial:
		n.Title = "Sent to " + who
		n.Body = "Some files were left out."
	case s.State == engine.StateDeclined:
		n.Title = who + " declined the transfer"
	default: // failed, or some recipients didn't finish
		n.Title = "Not delivered to " + failed(s.Peers)
		n.Body = "It can be resumed." // the session's error is worded for the CLI
		n.Actions = []Action{{DoRetry, "Try again"}}
	}
	return n, true
}

// choosable reports whether there is something to choose: several files, or
// a ZIP file to take from.
func choosable(s engine.SessionInfo) bool {
	return s.Text == nil && (s.Files > 1 || len(s.Names) == 1 && strings.EqualFold(filepath.Ext(s.Names[0]), ".zip"))
}

// Names lists the devices of a transfer, as a notification names them.
func Names(ps []engine.PeerState) string {
	var out []string
	for _, p := range ps {
		out = append(out, label(p))
	}
	return join(out)
}

func failed(ps []engine.PeerState) string {
	var out []string
	for _, p := range ps {
		if p.State != engine.StateCompleted {
			out = append(out, label(p))
		}
	}
	return join(out)
}

func label(p engine.PeerState) string {
	if p.Name != "" {
		return p.Name
	}
	if len(p.ID) > 8 {
		return p.ID[:8]
	}
	return p.ID
}

func join(s []string) string {
	switch len(s) {
	case 0:
		return "a device"
	case 1, 2:
		return strings.Join(s, " and ")
	}
	return fmt.Sprintf("%s and %d others", s[0], len(s)-1)
}

func what(s engine.SessionInfo) string {
	if s.Text != nil {
		return firstLine(s.Text.Data, "Text")
	}
	if len(s.Paths) == 1 {
		return fmt.Sprintf("%s (%s)", base(s.Paths[0]), Size(s.TotalBytes))
	}
	return fmt.Sprintf("%d files (%s)", len(s.Paths), Size(s.TotalBytes))
}

// Size is n as the window shows it: 314.6 MB.
func Size(n int64) string {
	v, unit := float64(n), "B"
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		if v < 1000 {
			break
		}
		v, unit = v/1000, u
	}
	if unit == "B" {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, unit)
}

func base(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func firstLine(s, fallback string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if s == "" {
		return fallback
	}
	if len(s) > 120 {
		s = s[:117] + "…"
	}
	return s
}

// Quiet is Do not disturb: notifications are dropped until a time.
type Quiet struct {
	mu    sync.Mutex
	until time.Time
}

// Until silences notifications until t (the zero time turns them back on).
func (q *Quiet) Until(t time.Time) { q.mu.Lock(); q.until = t; q.mu.Unlock() }

// Silenced reports whether notifications are off at now, and until when.
func (q *Quiet) Silenced(now time.Time) (bool, time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return now.Before(q.until), q.until
}

// Source is what the notifier reads: the daemon client in both modes.
type Source interface {
	Events(ctx context.Context) (<-chan events.Event, error)
	Session(ctx context.Context, id string) (engine.SessionInfo, error)
}

// Run follows src until ctx is done, reconnecting if the stream ends, and
// calls show for each notice that Quiet lets through.
func Run(ctx context.Context, src Source, q *Quiet, show func(Notice)) {
	// One notification per session outcome: a session that failed and is
	// later resumed to the end notifies again, a second recipient's event
	// for the same finished session doesn't.
	seen := map[string]bool{}
	Follow(ctx, src, func(ev events.Event) {
		if ev.Session == "" {
			return
		}
		if ev.Kind == events.Started { // more of what was left out is news again
			delete(seen, ev.Session+"/"+engine.StatePartial)
		}
		s, err := src.Session(ctx, ev.Session)
		if err != nil {
			return
		}
		n, ok := Decide(ev, s)
		if !ok || seen[s.ID+"/"+s.State] {
			return
		}
		seen[s.ID+"/"+s.State] = true
		if off, _ := q.Silenced(time.Now()); !off {
			show(n)
		}
	})
}

// Follow calls each for every core event until ctx is done, reconnecting
// if the stream ends.
func Follow(ctx context.Context, src interface {
	Events(ctx context.Context) (<-chan events.Event, error)
}, each func(events.Event)) {
	for ctx.Err() == nil {
		if evs, err := src.Events(ctx); err == nil {
			for ev := range evs {
				each(ev)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}
