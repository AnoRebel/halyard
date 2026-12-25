package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
)

// ReceiveSettings say where an always-on receiver (the daemon, the desktop
// app) saves transfers and when it asks first. They live in the state
// directory.
type ReceiveSettings struct {
	// Dest is the folder transfers are saved in; empty means
	// DefaultReceiveDir.
	Dest string `json:"dest"`
	// AskPaired asks before receiving from paired devices too (devices
	// trusted only for one transfer, through a code, are always asked).
	AskPaired bool `json:"ask_paired"`
	// Hidden stops announcing this device and answers identity probes only
	// from paired devices (visibility.go).
	Hidden bool `json:"hidden"`
	// Store names a storage-backend plugin that received files are handed
	// to once verified (and then removed here); empty keeps them here.
	Store string `json:"store"`
}

const receiveSettingsFile = "receive.json"

// DefaultReceiveDir is "Halyard" in the user's Downloads folder
// ($XDG_DOWNLOAD_DIR when set).
func DefaultReceiveDir() string {
	d := os.Getenv("XDG_DOWNLOAD_DIR")
	if d == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		d = filepath.Join(home, "Downloads")
	}
	return filepath.Join(d, "Halyard")
}

// ReceiveSettings returns the saved settings, Dest filled in.
func (e *Engine) ReceiveSettings() ReceiveSettings {
	var s ReceiveSettings
	if b, err := os.ReadFile(filepath.Join(e.cfg.StateDir, receiveSettingsFile)); err == nil {
		json.Unmarshal(b, &s)
	}
	if s.Dest == "" {
		s.Dest = DefaultReceiveDir()
	}
	return s
}

// SetReceiveSettings saves s; Dest must be absolute or empty (the default).
func (e *Engine) SetReceiveSettings(s ReceiveSettings) error {
	if s.Dest != "" && !filepath.IsAbs(s.Dest) {
		return fmt.Errorf("the destination %q is not an absolute path", s.Dest)
	}
	if s.Dest == DefaultReceiveDir() {
		s.Dest = ""
	}
	b, _ := json.Marshal(s)
	if err := os.WriteFile(filepath.Join(e.cfg.StateDir, receiveSettingsFile), b, 0o600); err != nil {
		return err
	}
	e.visibilityChanged()
	return nil
}

// PeerPort is the port other devices reach this one on (LAN and overlays).
func (e *Engine) PeerPort() int {
	if e.cfg.PeerPort != 0 {
		return e.cfg.PeerPort
	}
	return discovery.DefaultPort
}

// ServerListeners accept through the rendezvous server (hole punching,
// WebRTC, relay); none without one (UseRendezvous).
func (e *Engine) ServerListeners(ctx context.Context) ([]net.Listener, error) {
	if e.rendezvous() == nil {
		return nil, nil
	}
	var lns []net.Listener
	for _, t := range []string{rendezvous.TransportPunch, rendezvous.TransportWebRTC, rendezvous.TransportRelay} {
		l, err := e.Listen(ctx, t+":")
		if err != nil {
			for _, l := range lns {
				l.Close()
			}
			return nil, fmt.Errorf("cannot listen through the rendezvous server (%s): %w", t, err)
		}
		lns = append(lns, l)
	}
	return lns, nil
}

// Request is a transfer waiting for the user to accept or decline it
// (ReceiveOptions.UseSettings). Nothing is written before it is accepted.
type Request struct {
	Session  string `json:"session"`
	Peer     string `json:"peer"`
	PeerName string `json:"peer_name,omitempty"`
	// Paired is false for a device trusted only for this transfer (a code).
	Paired bool `json:"paired"`
	// Names are the top-level names (at most 20); Files counts every file.
	Names      []string  `json:"names,omitempty"`
	Files      int       `json:"files"`
	Text       bool      `json:"text,omitempty"`
	TotalBytes int64     `json:"total_bytes"`
	Time       time.Time `json:"time"`
}

// ErrNoRequest is returned by Answer for a session nobody is asked about.
var ErrNoRequest = errors.New("no session is waiting for an answer with that ID")

// askTimeout declines a request nobody answered.
const askTimeout = 10 * time.Minute

type pending struct {
	req    Request
	m      *manifest.Manifest
	answer chan answer
	looks  chan *look
	done   chan struct{} // closed when nobody waits any more
}

type answer struct {
	ok     bool
	choice transfer.Choice // empty: everything
}

// Requests lists the transfers waiting for an answer, oldest first.
func (e *Engine) Requests() []Request {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Request{}
	for _, p := range e.requests {
		out = append(out, p.req)
	}
	slices.SortFunc(out, func(a, b Request) int { return a.Time.Compare(b.Time) })
	return out
}

// Answer accepts or declines a waiting transfer.
func (e *Engine) Answer(session string, accept bool) error {
	return e.answer(session, answer{ok: accept})
}

func (e *Engine) answer(session string, a answer) error {
	e.mu.Lock()
	p := e.requests[session]
	delete(e.requests, session)
	e.mu.Unlock()
	if p == nil {
		return ErrNoRequest
	}
	p.answer <- a // buffered
	return nil
}

// contents returns the top-level names in m (at most 20) and its file count.
func contents(m *manifest.Manifest) (names []string, files int) {
	for _, f := range m.Files {
		if f.Type == "file" {
			files++
		}
		top, _, _ := strings.Cut(path.Clean(f.Path), "/")
		if len(names) < 20 && !slices.Contains(names, top) {
			names = append(names, top)
		}
	}
	return names, files
}

// renamed returns the names of contents as they are saved.
func renamed(top []string, names manifest.Names) []string {
	out := make([]string, len(top))
	for i, n := range top {
		out[i] = names.Apply(n)
	}
	return out
}

// ask holds a transfer until it is answered, ctx ends, or askTimeout.
func (e *Engine) ask(ctx context.Context, sess *session, m *manifest.Manifest, in transfer.Inside, paired bool) (a answer) {
	r := Request{Session: m.SessionID, Peer: sess.info.Peers[0].ID, PeerName: sess.info.Peers[0].Name,
		Paired: paired, Text: m.Text != nil, TotalBytes: m.TotalSize, Time: time.Now()}
	r.Names, r.Files = contents(m)
	p := &pending{req: r, m: m, answer: make(chan answer, 1), looks: make(chan *look), done: make(chan struct{})}
	defer close(p.done)
	e.mu.Lock()
	e.requests[r.Session] = p
	sess.info.State, sess.info.Peers[0].State = StateAsking, StateAsking
	sess.info.TotalBytes = m.TotalSize
	e.mu.Unlock()
	e.raw.Emit(events.Event{Kind: events.Requested, Session: r.Session, Direction: "receive", Peer: r.Peer, TotalBytes: r.TotalBytes})
	t := time.NewTimer(askTimeout)
	defer t.Stop()
	for waiting := true; waiting; {
		waiting = false
		select {
		case a = <-p.answer:
		case l := <-p.looks:
			l.do(in)
			waiting = in.Err() == nil
		case <-ctx.Done():
		case <-t.C:
		}
	}
	e.mu.Lock()
	if e.requests[r.Session] == p { // not one of a newer connection
		delete(e.requests, r.Session)
	}
	if a.ok {
		sess.info.State, sess.info.Peers[0].State = StateRunning, StateRunning
	}
	e.mu.Unlock()
	return a
}
