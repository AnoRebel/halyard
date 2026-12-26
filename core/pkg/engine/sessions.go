package engine

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/transport"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// DefaultAddr is where `halyard recv` listens on the loopback transport and
// where senders look when a peer has no known address.
const DefaultAddr = "127.0.0.1:47474"

// handshakeTimeout bounds the authenticated handshake on a new connection.
const handshakeTimeout = 30 * time.Second

// Capabilities names the features this core offers, so clients can show a
// feature's screens only where it exists (a desktop app may attach to an
// older halyard daemon). Later features add their names here.
func Capabilities() []string {
	return []string{"send", "receive", "pair", "drop", "cancel", "events", "measure", "server", "codes", "grants", "sync", "sync-folders", "themes", "plugins", "stats", "queue", "choose"}
}

// Session states.
const (
	StateRunning   = "running"
	StatePaused    = "paused" // resumable (journal or outbox kept)
	StateCompleted = "completed"
	StateFailed    = "failed" // resumable unless declined
	StateDeclined  = "declined"
	StateWaiting   = "waiting" // a recipient with no path right now; retried
	StateAsking    = "asking"  // a received transfer waits for the user to accept it
	StateQueued    = "queued"  // waits for its turn (TransferLimits)
	StatePartial   = "partial" // done, with some files left out by choice
	StateHeld      = "held"    // a recipient that hasn't answered yet (it asks its user, or is busy)
)

// Re-dialing a recipient: backoff between attempts, and how long a link
// that broke is retried without AutoResume.
const (
	retryMin        = 500 * time.Millisecond
	retryMax        = 30 * time.Second
	reconnectWindow = time.Minute
)

// PeerState is one recipient's (or the sender's) progress in a session.
type PeerState struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	State  string `json:"state"`
	Bytes  int64  `json:"bytes"`
	Chunks int    `json:"chunks"`
	Error  string `json:"error,omitempty"`
	// Path is the transport carrying this peer's connection; Fallback lists
	// the attempts that failed before it, in order.
	Path     string              `json:"path,omitempty"`
	Fallback []transport.Attempt `json:"fallback,omitempty"`
	// BytesPerSecond is the rolling speed (last 5 s), AverageBytesPerSecond
	// the average since this run started; both are absent before 2 s of data
	// and when not running. ETASeconds is the time left at the rolling speed.
	BytesPerSecond        float64 `json:"bytes_per_second,omitempty"`
	AverageBytesPerSecond float64 `json:"average_bytes_per_second,omitempty"`
	ETASeconds            int64   `json:"eta_seconds,omitempty"`
}

// setPath records which transport reached peer and what failed first.
func (e *Engine) setPath(s *session, peer string, tr transport.Transport, attempts []transport.Attempt) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range s.info.Peers {
		if s.info.Peers[i].ID != peer {
			continue
		}
		s.info.Peers[i].Fallback = nil
		for _, a := range attempts {
			if a.Error != "" {
				s.info.Peers[i].Fallback = append(s.info.Peers[i].Fallback, a)
			}
		}
		if tr != nil {
			s.info.Peers[i].Path = tr.Name()
		}
	}
	var names []string
	for _, p := range s.info.Peers {
		if p.Path != "" && !slices.Contains(names, p.Path) {
			names = append(names, p.Path)
		}
	}
	s.info.Path = strings.Join(names, "+")
}

func (e *Engine) setPeerState(s *session, peer, state string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range s.info.Peers {
		if p := &s.info.Peers[i]; p.ID == peer {
			p.State, p.Error = state, ""
			if err != nil {
				p.Error = err.Error()
			}
			if state != StateRunning {
				s.stopRate(p)
			}
		}
	}
	e.schedule() // a transfer that only waits for a device gives up its place
}

// deliver serves one recipient until it has everything, declines, or fails
// for good. A link that breaks after its handshake (network change, failed
// migration) is re-dialed over any path for reconnectWindow; the receiver
// recognises the session ID and asks only for chunks it is missing. With
// AutoResume, an unreachable recipient is retried until a path returns or
// the session is paused.
func (e *Engine) deliver(ctx context.Context, sess *session, s *transfer.Sender, id string, key []byte, t targetState) (err error) {
	addrs := t.Addrs
	var deadline time.Time // set once a link has been up
	backoff := retryMin
	// Once linked, the transfer reports its own end; a recipient never
	// reached would otherwise end without any event for consumers to see.
	defer func() {
		if err != nil && deadline.IsZero() && ctx.Err() == nil {
			e.raw.Emit(events.Event{Kind: events.Failed, Session: s.Manifest.SessionID, Direction: "send",
				Peer: id, TotalBytes: s.Manifest.TotalSize, Error: err.Error()})
		}
	}()
	for {
		linked, err := e.deliverOnce(ctx, sess, s, id, key, addrs)
		if linked {
			deadline, backoff = time.Now().Add(reconnectWindow), retryMin
		}
		if err == nil || ctx.Err() != nil || errors.Is(err, transfer.ErrDeclined) || errors.Is(err, transfer.ErrPartial) || errors.Is(err, secure.ErrRelayNeedsE2E) ||
			errors.Is(err, rendezvous.ErrClosedByServer) { // a limit or a ban: retrying meets the same answer
			return err
		}
		if !linked && !t.Fixed {
			// The device may have a new address since it was saved.
			fresh := e.lookUp(ctx, id)
			more := slices.ContainsFunc(fresh, func(a string) bool { return !slices.Contains(addrs, a) })
			for _, a := range addrs {
				if !slices.Contains(fresh, a) {
					fresh = append(fresh, a)
				}
			}
			if addrs = fresh; more {
				continue
			}
		}
		if !e.cfg.AutoResume && !t.Wait && (deadline.IsZero() || time.Now().After(deadline)) {
			return err
		}
		e.setPeerState(sess, id, StateWaiting, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, retryMax)
		e.setPeerState(sess, id, StateRunning, nil)
	}
}

// deliverOnce dials the recipient, authenticates, and serves it on one
// connection; linked reports whether the handshake succeeded.
func (e *Engine) deliverOnce(ctx context.Context, sess *session, s *transfer.Sender, id string, key []byte, addrs []string) (linked bool, err error) {
	m := s.Manifest
	conn, tr, attempts, err := e.dialAny(ctx, addrs, secure.Mode(m.Mode))
	e.setPath(sess, id, tr, attempts)
	if err != nil {
		return false, fmt.Errorf("cannot reach %s (%s): %w", id, attemptErrors(attempts), err)
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Pausing (cancel) must unblock reads and writes on the connection.
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	e.followNetwork(ctx, conn)
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	peer, err := secure.Initiate(conn, e.id, []byte(m.SessionID), key)
	conn.SetDeadline(time.Time{})
	if err != nil {
		return false, err
	}
	l := transfer.Link{Conn: wire.New(conn), Peer: peer, Path: tr.Name(), Relay: tr.Relay()}
	defer l.Conn.Close()
	if q, ok := tr.(*transport.QUIC); ok {
		addr := conn.RemoteAddr().String()
		l.Lane = func(ctx context.Context) (*wire.Conn, error) { return e.dialLane(ctx, q, addr, m.SessionID, key) }
	}
	return true, s.Serve(ctx, l)
}

func attemptErrors(as []transport.Attempt) string {
	var parts []string
	for _, a := range as {
		parts = append(parts, a.Endpoint.String()+": "+a.Error)
	}
	return strings.Join(parts, "; ")
}

// SessionInfo describes a session for status output and APIs.
type SessionInfo struct {
	ID         string               `json:"id"`
	Direction  string               `json:"direction"` // send | receive
	State      string               `json:"state"`
	Mode       string               `json:"mode,omitempty"`
	TotalBytes int64                `json:"total_bytes"`
	Path       string               `json:"path,omitempty"`
	Peers      []PeerState          `json:"peers"`
	Paths      []string             `json:"paths,omitempty"` // received files
	Text       *manifest.InlineText `json:"text,omitempty"`
	// BytesPerSecond sums the running peers' rolling speeds; ETASeconds is
	// the longest of their times left.
	BytesPerSecond float64 `json:"bytes_per_second,omitempty"`
	ETASeconds     int64   `json:"eta_seconds,omitempty"`
	Error          string  `json:"error,omitempty"`
	// StartedAt is when data first moved, after the receiver accepted; it
	// stays through pauses and restarts. EndedAt is when the session ended,
	// in whatever way; a paused one hasn't.
	StartedAt time.Time `json:"started_at,omitzero"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	// Anonymous: the session ran on a throwaway identity (Config.Anonymous).
	Anonymous bool `json:"anonymous,omitempty"`
	// Priority is high, normal or low (queue.go).
	Priority string `json:"priority"`
	// Names are the top-level names (at most 20); Files counts every file.
	Names []string `json:"names,omitempty"`
	Files int      `json:"files,omitempty"`
	// Interrupted: queued because a transfer of a higher priority took its
	// place; it goes on by itself.
	Interrupted bool `json:"interrupted,omitempty"`
	// Left counts the files left out of a received transfer (StatePartial);
	// CanFetch: FetchMore can still get them.
	Left     int  `json:"left,omitempty"`
	CanFetch bool `json:"can_fetch,omitempty"`
}

type session struct {
	place   place
	info    SessionInfo
	started time.Time        // this run
	rates   map[string]*rate // by peer ID
	base    map[string]int64 // bytes a peer had before this run
	cancel  context.CancelFunc
	done    chan struct{}
}

func (e *Engine) peerName(id string) string {
	if p, err := e.peers.Find(id); err == nil {
		return p.Name
	}
	return ""
}

func (s *session) peer(id string) *PeerState {
	for i := range s.info.Peers {
		if s.info.Peers[i].ID == id {
			return &s.info.Peers[i]
		}
	}
	s.info.Peers = append(s.info.Peers, PeerState{ID: id, State: StateRunning})
	return &s.info.Peers[len(s.info.Peers)-1]
}

// track folds one raw event into session state, adds speed and ETA, and
// passes it on to Events subscribers. It runs as the raw bus's Handle, on
// the goroutine that emitted the event, so a session's state (its average
// speed included) is complete before the code that emitted moves on.
func (e *Engine) track(ev events.Event) {
	var first *SessionInfo
	e.mu.Lock()
	if s := e.sessions[ev.Session]; s != nil && ev.Peer != "" {
		p := s.peer(ev.Peer)
		p.Bytes, p.Chunks = max(p.Bytes, ev.Bytes), max(p.Chunks, ev.Chunks)
		if ev.Kind == events.Started {
			p.Bytes = ev.Bytes // what the receiver has
			if s.base == nil {
				s.base = map[string]int64{}
			}
			if _, ok := s.base[p.ID]; !ok {
				s.base[p.ID] = ev.Bytes
			}
		}
		if (ev.Kind == events.Started || ev.Kind == events.Progress) && len(s.info.Peers) == 1 && ev.TotalBytes > 0 {
			s.info.TotalBytes = ev.TotalBytes // less when only some files are taken
		}
		if (ev.Kind == events.Started || ev.Kind == events.Progress) && s.info.StartedAt.IsZero() {
			s.info.StartedAt = ev.Time
			first = &SessionInfo{ID: s.info.ID, Direction: s.info.Direction}
		}
		switch ev.Kind {
		case events.Completed:
			p.State = StateCompleted
		case events.Failed:
			p.State, p.Error = StateFailed, ev.Error
		case events.Declined:
			p.State = StateDeclined
		case events.Partial:
			p.State = StatePartial
		case events.Paused:
			p.State = StatePaused
		case events.Held:
			p.State = StateHeld
			e.schedule()
		case events.Started:
			if p.State == StateHeld {
				p.State = StateRunning
			}
		}
		switch p.State {
		case StateRunning:
			s.measureRate(p, ev.Time)
		case StateCompleted, StatePartial:
			s.finishRate(p, ev.Time)
		default:
			s.stopRate(p)
		}
		ev.BytesPerSecond, ev.AverageBytesPerSecond, ev.ETASeconds = p.BytesPerSecond, p.AverageBytesPerSecond, p.ETASeconds
	}
	e.mu.Unlock()
	if first != nil {
		e.saveStart(*first, ev.Time)
	}
	e.events.Emit(ev)
}

// startFile holds a session's StartedAt beside its other saved files, so
// they are deleted together.
func (e *Engine) startFile(i SessionInfo) string {
	if !transfer.ValidSID(i.ID) {
		return "" // no such file: reading and writing it fail
	}
	if i.Direction == "send" {
		return transfer.OutboxFile(e.cfg.StateDir, i.ID, "started")
	}
	return journal.File(e.cfg.StateDir, i.ID, "started")
}

// saveStart is best effort: without it, a resumed session after a restart
// counts from its resume.
func (e *Engine) saveStart(i SessionInfo, at time.Time) {
	os.WriteFile(e.startFile(i), []byte(at.Format(time.RFC3339Nano)), 0o600)
}

func (e *Engine) savedStart(i SessionInfo) time.Time {
	b, _ := os.ReadFile(e.startFile(i))
	t, _ := time.Parse(time.RFC3339Nano, string(b))
	return t
}

// measureRate records p's progress at now and updates its speed and ETA,
// and the session's. Callers hold e.mu.
func (s *session) measureRate(p *PeerState, now time.Time) {
	if s.rates == nil {
		s.rates = map[string]*rate{}
	}
	r := s.rates[p.ID]
	if r == nil {
		r = &rate{}
		s.rates[p.ID] = r
	}
	r.add(now, p.Bytes)
	p.BytesPerSecond, p.AverageBytesPerSecond, p.ETASeconds = 0, 0, 0
	if roll, avg, ok := r.speeds(now); ok {
		p.BytesPerSecond, p.AverageBytesPerSecond = roll, avg
		p.ETASeconds = eta(s.info.TotalBytes-p.Bytes, roll)
	}
	s.sumRates()
}

// finishRate clears p's speed and keeps its average over the run (a
// completed transfer). Callers hold e.mu.
func (s *session) finishRate(p *PeerState, now time.Time) {
	r := s.rates[p.ID]
	var avg float64
	var ok bool
	if r != nil {
		r.add(now, p.Bytes)
		avg, ok = r.average(now)
	}
	s.stopRate(p)
	if ok {
		p.AverageBytesPerSecond = avg
	}
}

// stopRate clears p's speed: it isn't running. Callers hold e.mu.
func (s *session) stopRate(p *PeerState) {
	if r := s.rates[p.ID]; r != nil {
		r.reset()
	}
	p.BytesPerSecond, p.AverageBytesPerSecond, p.ETASeconds = 0, 0, 0
	s.sumRates()
}

func (s *session) sumRates() {
	s.info.BytesPerSecond, s.info.ETASeconds = 0, 0
	for _, p := range s.info.Peers {
		s.info.BytesPerSecond += p.BytesPerSecond
		s.info.ETASeconds = max(s.info.ETASeconds, p.ETASeconds)
	}
}

func (e *Engine) register(info SessionInfo, cancel context.CancelFunc) (*session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.sessions[info.ID]; s != nil && active(s.info.State) {
		if s.info.Direction != "receive" || s.info.State == StateRunning {
			return nil, fmt.Errorf("session %s is already running", info.ID)
		}
		s.cancel() // it only waited, and its sender connected again
	}
	info.StartedAt = e.savedStart(info)
	info.Anonymous = e.cfg.Anonymous
	info.Priority = cmp.Or(info.Priority, PriorityNormal)
	e.arrivals++
	e.forgetFinished(maxFinished)
	if old := e.sessions[info.ID]; old != nil { // shown until the receiver says what it has
		for i := range info.Peers {
			for _, p := range old.info.Peers {
				if p.ID == info.Peers[i].ID {
					info.Peers[i].Bytes = p.Bytes
				}
			}
		}
	}
	s := &session{info: info, place: place{rank: priorityRank(info.Priority), order: e.arrivals}, started: time.Now(), cancel: cancel, done: make(chan struct{})}
	e.sessions[info.ID] = s
	return s, nil
}

func (e *Engine) finish(s *session, f func(*SessionInfo)) {
	e.mu.Lock()
	f(&s.info)
	if endKinds[s.info.State] != "" && s.info.State != StatePaused {
		s.info.EndedAt = time.Now()
	}
	i := s.info
	i.Peers = slices.Clone(i.Peers) // track keeps writing the session's own slice
	replaced := e.sessions[i.ID] != s
	base := maps.Clone(s.base)
	e.mu.Unlock()
	if replaced { // its sender connected again: the new session reports
		close(s.done)
		return
	}
	if i.State == StatePartial {
		os.Remove(e.startFile(i)) // getting more files later is a run of its own
	}
	e.record(i, s.started, base) // before Wait returns, so callers see the row
	close(s.done)
	// The session's own last event, without a peer: per-peer events arrive
	// before the session's state settles, so followers learn the outcome here.
	if k := endKinds[i.State]; k != "" {
		e.raw.Emit(events.Event{Kind: k, Session: i.ID, Direction: i.Direction, TotalBytes: i.TotalBytes, Error: i.Error})
	}
	if e.cfg.Plugins != nil {
		go e.afterSession(i)
	}
}

var endKinds = map[string]string{StateCompleted: events.Completed, StateFailed: events.Failed, StateDeclined: events.Declined, StatePaused: events.Paused, StatePartial: events.Partial}

// Target is a recipient: a paired peer (name or ID) and optionally where
// to reach it.
//
// Peer "@SOURCE" is a group: every paired peer found on that source. With
// Source and no Addr, the peer's address on that source is discovered. Via
// names one of the peer's connections (see Connections) and sends over it
// only, with no fallback.
type Target struct {
	Peer   string `json:"peer"`
	Addr   string `json:"addr,omitempty"`
	Source string `json:"source,omitempty"`
	Via    string `json:"via,omitempty"`
}

// SendRequest describes a new outgoing session.
type SendRequest struct {
	Paths []string `json:"paths,omitempty"`
	// Names sends some of Paths (as given there) under another name.
	Names         map[string]string `json:"names,omitempty"`
	Text          string            `json:"text,omitempty"`
	ContentType   string            `json:"content_type,omitempty"`
	To            []Target          `json:"to"`
	Mode          string            `json:"mode,omitempty"` // e2e (default) | transport | none
	Parts         int               `json:"parts,omitempty"`
	PartSize      int64             `json:"part_size,omitempty"`
	Seeding       bool              `json:"seeding,omitempty"`
	NoCompression bool              `json:"no_compression,omitempty"`
	Priority      string            `json:"priority,omitempty"` // high | normal (default) | low
	// Wait keeps trying a recipient that can't be reached until it is back,
	// as Config.AutoResume does for every send.
	Wait bool `json:"wait,omitempty"`
}

type targetState struct {
	Addrs []string `json:"addrs"`           // tried in transport preference order
	Fixed bool     `json:"fixed,omitempty"` // the user chose the address or connection
	Done  bool     `json:"done"`
	Wait  bool     `json:"wait,omitempty"` // SendRequest.Wait
	// Partial is when the recipient took only some of the files.
	Partial time.Time `json:"partial,omitzero"`
}

// Send prepares a session, saves it so it survives restarts, and starts it
// in the background. Use Wait to block until it ends.
func (e *Engine) Send(ctx context.Context, req SendRequest) (SessionInfo, error) {
	mode, err := secure.ParseMode(req.Mode)
	if err != nil {
		return SessionInfo{}, err
	}
	if len(req.To) == 0 {
		return SessionInfo{}, errors.New("no recipients")
	}
	if err := validPriority(cmp.Or(req.Priority, PriorityNormal)); err != nil {
		return SessionInfo{}, err
	}
	if (len(req.Paths) == 0) == (req.Text == "") {
		return SessionInfo{}, errors.New("send either files/directories or text")
	}
	to, err := e.resolveTargets(ctx, req.To)
	if err != nil {
		return SessionInfo{}, err
	}
	targets := map[string]targetState{}
	o := transfer.Options{Sender: manifest.Party{ID: e.id.ID(), Key: e.id.Public()}, Mode: string(mode),
		Compression: !req.NoCompression, Seeding: req.Seeding, Params: e.cfg.Chunking,
		Parts: req.Parts, MaxPartSize: req.PartSize, Open: e.cfg.OpenSource, Names: req.Names}
	for _, t := range to {
		p, err := e.peers.Find(t.Peer)
		if err != nil {
			return SessionInfo{}, err
		}
		if _, dup := targets[p.ID]; dup {
			continue
		}
		addrs := []string{t.Addr} // an explicit address (or --source) pins the path
		switch {
		case t.Via != "":
			if addrs, err = e.viaAddrs(ctx, p.ID, t, mode); err != nil {
				return SessionInfo{}, err
			}
		case t.Addr == "":
			addrs = e.candidates(ctx, p)
		}
		targets[p.ID] = targetState{Addrs: addrs, Fixed: t.Via != "" || t.Addr != "", Wait: req.Wait}
		o.Recipients = append(o.Recipients, manifest.Party{ID: p.ID, Key: p.Key})
	}
	var m *manifest.Manifest
	var src transfer.Sources
	var meta map[string]string
	if req.Text != "" {
		m, err = transfer.PrepareText(req.Text, req.ContentType, o)
	} else {
		o.Keep, meta = e.pluginTransform(ctx, req.Paths, req.Names)
		m, src, _, err = transfer.Prepare(req.Paths, o)
	}
	if err != nil {
		return SessionInfo{}, err
	}
	m.Meta = meta
	enc, err := manifest.Encode(m)
	if err != nil {
		return SessionInfo{}, err
	}
	s := &transfer.Sender{Manifest: m, Encoded: enc, Sig: transfer.SignManifest(e.id.Sign, enc), Sources: src}
	if mode == secure.ModeE2E {
		if s.Key, err = secure.NewContentKey([]byte(m.SessionID)); err != nil {
			return SessionInfo{}, err
		}
	}
	if err := transfer.SaveOutbox(e.cfg.StateDir, s); err != nil {
		return SessionInfo{}, err
	}
	if err := e.saveTargets(m.SessionID, targets); err != nil {
		return SessionInfo{}, err
	}
	if req.Priority != "" && req.Priority != PriorityNormal {
		e.savePriority(m.SessionID, req.Priority)
	}
	return e.startSend(ctx, s, targets)
}

func (e *Engine) saveTargets(sid string, t map[string]targetState) error {
	b, _ := json.Marshal(t)
	return os.WriteFile(transfer.OutboxFile(e.cfg.StateDir, sid, "targets.json"), b, 0o600)
}

func (e *Engine) startSend(ctx context.Context, s *transfer.Sender, targets map[string]targetState) (SessionInfo, error) {
	s.Open = e.cfg.OpenSource
	m := s.Manifest
	s.Codec, s.Events = e.codec, &e.raw
	info := SessionInfo{ID: m.SessionID, Direction: "send", State: StateRunning, Mode: m.Mode, TotalBytes: m.TotalSize, Text: m.Text, Priority: e.savedPriority(m.SessionID)}
	info.Names, info.Files = contents(m)
	for _, r := range m.Recipients {
		st := StateRunning
		switch t := targets[r.ID]; {
		case t.Done && !t.Partial.IsZero():
			st = StatePartial
		case t.Done:
			st = StateCompleted
		}
		info.Peers = append(info.Peers, PeerState{ID: r.ID, Name: e.peerName(r.ID), State: st})
	}
	rctx, cancel := detach(ctx)
	sess, err := e.register(info, cancel)
	if err != nil {
		cancel()
		return SessionInfo{}, err
	}
	go func() {
		defer cancel()
		var results map[string]error
		allDone, allDeclined := false, false
		for {
			run, stop := context.WithCancel(rctx)
			if m.Text == nil && !e.enter(rctx, sess, stop) {
				stop()
				break // paused or canceled while it waited
			}
			results = e.deliverAll(run, sess, s, targets)
			stop()
			allDone, allDeclined = true, len(results) > 0
			for id, err := range results {
				// A declined recipient is finished too: resuming would be declined again.
				declined := errors.Is(err, transfer.ErrDeclined)
				allDeclined = allDeclined && declined
				partial := errors.Is(err, transfer.ErrPartial)
				if err == nil || declined || partial {
					t := targets[id]
					t.Done, t.Partial = true, time.Time{}
					if partial {
						t.Partial = time.Now()
					}
					targets[id] = t
				} else {
					allDone = false
				}
			}
			if !e.leave(sess) || allDone || rctx.Err() != nil {
				break
			}
			e.resetPeers(sess, results)
		}
		kept := anyKept(targets)
		if allDone && !kept {
			transfer.RemoveOutbox(e.cfg.StateDir, m.SessionID)
		} else {
			e.saveTargets(m.SessionID, targets)
		}
		e.finish(sess, func(i *SessionInfo) {
			for k := range i.Peers {
				p := &i.Peers[k]
				err, tried := results[p.ID]
				switch {
				case !tried && active(p.State): // stopped while it waited for its turn
					p.State = StatePaused
				case !tried:
				case err == nil:
					p.State = StateCompleted
				case errors.Is(err, transfer.ErrPartial):
					p.State = StatePartial
				case errors.Is(err, transfer.ErrDeclined):
					p.State = StateDeclined
				case rctx.Err() != nil:
					p.State = StatePaused
				default:
					p.State, p.Error = StateFailed, err.Error()
				}
			}
			switch {
			case allDone && allDeclined:
				i.State = StateDeclined
			case allDone && kept:
				i.State = StatePartial
			case allDone:
				i.State = StateCompleted
			case rctx.Err() != nil:
				i.State = StatePaused
			default:
				i.State = StateFailed
				var why []string
				for _, p := range i.Peers {
					if p.State == StateFailed && !slices.Contains(why, p.Error) {
						why = append(why, p.Error)
					}
				}
				i.Error = strings.Join(why, "; ")
			}
		})
	}()
	return sess.snapshot(e), nil
}

// deliverAll serves every recipient that isn't done yet and returns how
// each ended.
func (e *Engine) deliverAll(ctx context.Context, sess *session, s *transfer.Sender, targets map[string]targetState) map[string]error {
	var mu sync.Mutex
	results := map[string]error{}
	var wg sync.WaitGroup
	for _, r := range s.Manifest.Recipients {
		t := targets[r.ID]
		if t.Done {
			continue
		}
		wg.Go(func() {
			err := e.deliver(ctx, sess, s, r.ID, r.Key, t)
			mu.Lock()
			results[r.ID] = err
			mu.Unlock()
		})
	}
	wg.Wait()
	return results
}

// resetPeers makes the recipients an interrupted run stopped active again.
func (e *Engine) resetPeers(s *session, results map[string]error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range s.info.Peers {
		p := &s.info.Peers[i]
		if err, ran := results[p.ID]; ran && err != nil && !errors.Is(err, transfer.ErrDeclined) && !errors.Is(err, transfer.ErrPartial) {
			p.State, p.Error = StateRunning, ""
		}
	}
}

func (s *session) snapshot(e *Engine) SessionInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := s.info
	i.Peers = append([]PeerState(nil), s.info.Peers...)
	return i
}

// Wait blocks until session sid ends (or ctx is done) and returns its final
// state.
func (e *Engine) Wait(ctx context.Context, sid string) (SessionInfo, error) {
	e.mu.Lock()
	s := e.sessions[sid]
	e.mu.Unlock()
	if s == nil {
		return SessionInfo{}, fmt.Errorf("session %s is not running in this process", sid)
	}
	select {
	case <-s.done:
	case <-ctx.Done():
		return s.snapshot(e), ctx.Err()
	}
	return s.snapshot(e), nil
}

// Pause stops a running session; its state stays on disk for Resume.
func (e *Engine) Pause(sid string) error {
	e.mu.Lock()
	s := e.sessions[sid]
	ok := s != nil && (s.info.State == StateRunning || s.info.State == StateQueued)
	e.mu.Unlock()
	if !ok {
		return fmt.Errorf("session %s is not running", sid)
	}
	s.cancel()
	<-s.done
	return nil
}

// Cancel stops a session if it runs in this process and deletes its saved
// state: an outgoing session's outbox, or an incoming one's journal and
// partial data. It cannot be resumed afterwards: a sender that reconnects
// is told the transfer was declined.
//
// ponytail: remembered until the engine closes; a sender that comes back
// after that starts the transfer again from the beginning.
func (e *Engine) Cancel(sid string) error {
	e.mu.Lock()
	s := e.sessions[sid]
	e.markCanceled(sid) // before the connection ends: the sender is back within a second
	found := s != nil
	stop := found && active(s.info.State)
	e.mu.Unlock()
	if stop {
		s.cancel()
		<-s.done
	}
	dir := "send"
	if found {
		dir = s.info.Direction
	}
	if _, err := os.Stat(transfer.OutboxFile(e.cfg.StateDir, sid, "")); err == nil {
		if err := transfer.RemoveOutbox(e.cfg.StateDir, sid); err != nil {
			return err
		}
		found = true
	}
	if j, err := journal.Open(e.cfg.StateDir, sid); err == nil {
		if err := j.Discard(); err != nil {
			return err
		}
		found, dir = true, "receive"
	}
	if !found {
		return fmt.Errorf("no session %s", sid)
	}
	e.mu.Lock()
	delete(e.sessions, sid)
	e.mu.Unlock()
	e.raw.Emit(events.Event{Kind: events.Canceled, Session: sid, Direction: dir})
	return nil
}

// markCanceled has a sender that comes back with this session declined.
// Callers hold e.mu.
func (e *Engine) markCanceled(sid string) {
	if e.canceled == nil {
		e.canceled = map[string]bool{}
	}
	e.canceled[sid] = true
	delete(e.choices, sid)
}

// ErrReceiveSide is returned by Resume for a session this device receives:
// it resumes when the sender reconnects (keep `halyard recv` running).
var ErrReceiveSide = errors.New("this device receives that session; it resumes when the sender reconnects")

// Resume restarts an unfinished outgoing session from its saved state.
func (e *Engine) Resume(ctx context.Context, sid string) (SessionInfo, error) {
	s, err := transfer.LoadOutbox(e.cfg.StateDir, sid, e.codec)
	if errors.Is(err, os.ErrNotExist) {
		if _, jerr := journal.Load(e.cfg.StateDir, sid); jerr == nil {
			return SessionInfo{}, ErrReceiveSide
		}
		return SessionInfo{}, fmt.Errorf("no unfinished session %s", sid)
	}
	if err != nil {
		return SessionInfo{}, err
	}
	targets, err := e.loadTargets(sid)
	if err != nil {
		return SessionInfo{}, err
	}
	if allDone(targets) {
		return SessionInfo{}, fmt.Errorf("session %s is done; its recipient can ask for the files it left out", sid)
	}
	return e.startSend(ctx, s, targets)
}

// Sessions lists running sessions in this process plus unfinished sessions
// saved on disk: the last started first, then the saved ones by ID.
func (e *Engine) Sessions() []SessionInfo {
	e.mu.Lock()
	var out []SessionInfo
	seen := map[string]bool{}
	here := slices.SortedFunc(maps.Values(e.sessions), func(a, b *session) int { return b.started.Compare(a.started) })
	for _, s := range here {
		i := s.info
		i.Peers = append([]PeerState(nil), s.info.Peers...)
		out = append(out, i)
		seen[i.ID] = true
	}
	e.mu.Unlock()
	ids, _ := transfer.ListOutbox(e.cfg.StateDir)
	for _, id := range ids {
		if seen[id] {
			continue
		}
		info := SessionInfo{ID: id, Direction: "send", State: StatePaused, Priority: e.savedPriority(id)}
		info.StartedAt = e.savedStart(info)
		if s, err := transfer.LoadOutbox(e.cfg.StateDir, id, e.codec); err == nil {
			info.Mode, info.TotalBytes, info.Text = s.Manifest.Mode, s.Manifest.TotalSize, s.Manifest.Text
			info.Names, info.Files = contents(s.Manifest)
			if ts, err := e.loadTargets(id); err == nil && allDone(ts) {
				if !anyKept(ts) { // nobody asked for the rest in time
					transfer.RemoveOutbox(e.cfg.StateDir, id)
					continue
				}
				info.State = StatePartial
			}
			for _, r := range s.Manifest.Recipients {
				info.Peers = append(info.Peers, PeerState{ID: r.ID, Name: e.peerName(r.ID), State: info.State})
			}
		}
		out = append(out, info)
		seen[id] = true
	}
	jids, _ := journal.List(e.cfg.StateDir)
	for _, id := range jids {
		if seen[id] {
			continue
		}
		info := SessionInfo{ID: id, Direction: "receive", State: StatePaused, Priority: PriorityNormal}
		info.StartedAt = e.savedStart(info)
		if s, err := journal.Load(e.cfg.StateDir, id); err == nil {
			m := s.Manifest
			if s.Undecided { // left by a program that stopped; the sender asks again
				journal.Discard(e.cfg.StateDir, id)
				continue
			}
			if s.Partial {
				if time.Since(s.Changed) > keepPartial {
					journal.Discard(e.cfg.StateDir, id)
					continue
				}
				info.State, info.Left, info.CanFetch = StatePartial, len(s.Left), true
			}
			info.Mode, info.TotalBytes = m.Mode, s.Wanted
			info.Names, info.Files = contents(m)
			info.Names = renamed(info.Names, s.Names)
			info.Peers = []PeerState{{ID: m.Sender.ID, Name: e.peerName(m.Sender.ID), State: info.State, Bytes: s.Bytes}}
		}
		out = append(out, info)
	}
	return out
}

// ReceiveOptions control an incoming-session listener.
type ReceiveOptions struct {
	// Persist has ReceiveOnce go on waiting after an interrupted session,
	// until its sender resumes it. OnDone hears of the interruption.
	Persist   bool
	Dest      string
	Collision journal.Collision
	// AllowNone accepts unencrypted (mode none) sessions; off by default.
	AllowNone bool
	// Only accepts just this session ID (resuming a specific session).
	Only string
	// Accept is asked before anything is written; nil accepts.
	Accept func(m *manifest.Manifest, from peers.Peer) bool
	// Choose, if set, says which files to take,
	// for transfers the user isn't asked about; an empty choice takes all,
	// an error declines.
	Choose func(m *manifest.Manifest, in transfer.Inside) (transfer.Choice, error)
	// OnDone is called when each session ends.
	OnDone func(SessionInfo)
	// Code, if set, is a one-shot code this device waits on: its exchange
	// arrives on the same listeners as sessions.
	Code *Code
	// UseSettings takes the destination from ReceiveSettings at each session
	// (Dest is ignored) and asks the user (Requests, Answer) before
	// receiving from a device trusted only through a code, or from any
	// device when AskPaired is on.
	UseSettings bool
}

// Receive accepts sessions from paired peers on ln until ctx is done.
// It closes ln when it returns.
func (e *Engine) Receive(ctx context.Context, ln net.Listener, o ReceiveOptions) error {
	return e.ReceiveOn(ctx, []net.Listener{ln}, o)
}

// ReceiveOn accepts on every listener (e.g. LAN, punched QUIC, relay) until
// ctx is done or all of them stop; it returns the first listener error, if
// ctx did not end. It closes the listeners.
func (e *Engine) ReceiveOn(ctx context.Context, lns []net.Listener, o ReceiveOptions) error {
	errc := make(chan error, len(lns))
	for _, ln := range lns {
		go func() { errc <- e.accept(ctx, ln, o) }()
	}
	var first error
	for range lns {
		if err := <-errc; err != nil && first == nil {
			first = err
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return first
}

func (e *Engine) accept(ctx context.Context, ln net.Listener, o ReceiveOptions) error {
	tr := e.reg.Transports()[0]
	if l, ok := ln.(*Listener); ok {
		tr = l.Transport
	}
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	defer ln.Close()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go e.receiveOne(ctx, conn, tr, o)
	}
}

// ReceiveOnce receives until the first session ends and returns it.
func (e *Engine) ReceiveOnce(ctx context.Context, ln net.Listener, o ReceiveOptions) (SessionInfo, error) {
	return e.ReceiveOnceOn(ctx, []net.Listener{ln}, o)
}

// ReceiveOnceOn is ReceiveOnce on several listeners.
func (e *Engine) ReceiveOnceOn(ctx context.Context, lns []net.Listener, o ReceiveOptions) (SessionInfo, error) {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var got SessionInfo
	var ok bool
	var once sync.Once
	done := o.OnDone
	o.OnDone = func(i SessionInfo) {
		if o.Persist && i.State == StatePaused && rctx.Err() == nil {
			if done != nil {
				done(i)
			}
			return
		}
		once.Do(func() {
			got, ok = i, true
			if done != nil {
				done(i)
			}
			cancel()
		})
	}
	err := e.ReceiveOn(rctx, lns, o)
	if !ok {
		if err == nil {
			err = ctx.Err()
		}
		return SessionInfo{}, err
	}
	return got, nil
}

func (e *Engine) receiveOne(ctx context.Context, conn net.Conn, tr transport.Transport, o ReceiveOptions) {
	if transport.IsProbe(conn) {
		e.answerProbe(conn)
		return
	}
	defer conn.Close()
	if e.hasTickets() { // only then: peeking hides the connection's own type (migration)
		var tok []byte
		if tok, conn = ticketJoin(conn); tok != nil {
			e.answerTicket(conn, tok)
			return
		}
	}
	if o.Code != nil {
		var code bool
		if code, conn = isCode(conn); code {
			e.answerCode(conn, tr, o.Code)
			return
		}
	}
	var from peers.Peer
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	sid, peer, err := secure.Respond(conn, e.id, func(sid []byte, key ed25519.PublicKey) bool {
		if isMeasure(sid) {
			return true // answered below, refused there if not paired
		}
		if isFS(sid) {
			_, ok := e.peers.ByKey(key) // a code peer too (halyard share)
			return ok
		}
		if isSync(sid) || isThemes(sid) {
			return e.pairedKey(key)
		}
		if isLane(sid) {
			return e.lane(sid, key) != nil
		}
		if isRest(sid) {
			return e.pairedKey(key)
		}
		p, ok := e.peers.ByKey(key)
		from = p
		return ok && (o.Only == "" || string(sid) == o.Only)
	})
	if err != nil {
		return
	}
	if isMeasure(sid) {
		e.answerMeasure(conn, peer.ID, e.pairedKey(peer.Key), tr.Name())
		return
	}
	if isFS(sid) {
		e.answerFS(ctx, conn, tr, sid, peer)
		return
	}
	if isSync(sid) {
		e.answerSync(ctx, conn, tr, sid, peer)
		return
	}
	if isThemes(sid) {
		e.answerThemes(ctx, conn, tr, sid, peer)
		return
	}
	if isRest(sid) {
		e.answerRest(ctx, conn, strings.TrimPrefix(string(sid), restPrefix), peer)
		return
	}
	conn.SetDeadline(time.Time{})
	if isLane(sid) {
		if join := e.lane(sid, peer.Key); join != nil {
			defer context.AfterFunc(ctx, func() { conn.Close() })()
			join(wire.New(conn))
		}
		return
	}
	rctx, cancel := detach(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	defer context.AfterFunc(rctx, func() { conn.Close() })()
	info := SessionInfo{ID: string(sid), Direction: "receive", State: StateRunning, Path: tr.Name(),
		Peers: []PeerState{{ID: peer.ID, Name: from.Name, State: StateRunning}}}
	dest, paired, ask := o.Dest, e.pairedKey(peer.Key), false
	if o.UseSettings {
		s := e.ReceiveSettings()
		dest, ask = s.Dest, !paired || s.AskPaired
		if os.MkdirAll(dest, 0o755) != nil {
			return
		}
	}
	sess, err := e.register(info, cancel)
	if err != nil {
		return
	}
	entered := false
	r := &transfer.Receiver{KeepRest: paired,
		State: e.cfg.StateDir, Dest: dest, Codec: e.codec, Events: &e.raw,
		Collision: o.Collision, Zstd: true, Part: -1, Path: tr.Name(), Relay: tr.Relay(),
		Accept: func(m *manifest.Manifest) bool {
			if m.SessionID != string(sid) {
				return false
			}
			// Known now: show the size (progress, time left) while it runs, not only once done.
			e.mu.Lock()
			sess.info.Mode, sess.info.TotalBytes = m.Mode, m.TotalSize
			sess.info.Names, sess.info.Files = contents(m)
			canceled := e.canceled[m.SessionID]
			e.mu.Unlock()
			if canceled {
				return false
			}
			if m.Mode == string(secure.ModeNone) && !o.AllowNone {
				return false
			}
			if o.Accept != nil && !o.Accept(m, from) {
				return false
			}
			if paired && !e.pluginAllows(rctx, peer.ID, from.Name) {
				return false
			}
			return true
		},
		Choose: func(m *manifest.Manifest, in transfer.Inside) (transfer.Choice, bool) {
			c, ok := e.choose(rctx, sess, m, in, o, paired, ask)
			if !ok || m.Text != nil {
				if !ok && rctx.Err() == nil && (in == nil || in.Err() == nil) {
					e.mu.Lock()
					e.markCanceled(m.SessionID) // an older sender may come back after a look
					e.mu.Unlock()
				}
				return c, ok
			}
			names := c.Names
			if s, err := journal.Load(e.cfg.StateDir, m.SessionID); err == nil { // given before
				names = s.Names.With(names)
			}
			e.mu.Lock()
			sess.info.Names = renamed(sess.info.Names, names)
			full := e.held() >= maxHeld
			e.mu.Unlock()
			if full {
				cancel() // the sender tries again later
				return c, false
			}
			entered = e.enter(rctx, sess, nil)
			return c, entered
		}}
	if _, ok := tr.(*transport.QUIC); ok {
		r.Lanes = func(join func(*wire.Conn)) func() { return e.takeLanes(string(sid), peer.Key, join) }
	}
	res, err := r.Receive(rctx, wire.New(conn), peer)
	if entered {
		e.leave(sess)
	}
	// Close before reporting the session done: callers (recv) may exit then,
	// and closing waits until the last message has reached the sender.
	conn.Close()
	e.finish(sess, func(i *SessionInfo) {
		p := &i.Peers[0]
		switch {
		case err == nil:
			i.State, p.State = StateCompleted, StateCompleted
			if res.Manifest != nil {
				i.Mode, i.TotalBytes = res.Manifest.Mode, res.Manifest.TotalSize
			}
			i.Paths, i.Text = append(receivedFiles(res), res.Unpacked...), res.Text
			if len(res.Problems) > 0 {
				i.Error = strings.Join(res.Problems[:min(len(res.Problems), 3)], "; ")
			}
			delete(e.choices, i.ID)
			switch {
			case len(res.Left) > 0:
				i.State, p.State = StatePartial, StatePartial
				i.Left, i.CanFetch, i.TotalBytes = len(res.Left), res.Kept, max(res.Size, p.Bytes)
			case !res.Complete:
				i.State, p.State = StatePaused, StatePaused
			case res.Files != nil:
				i.TotalBytes = max(res.Size, p.Bytes)
			}
		case errors.Is(err, transfer.ErrDeclined):
			i.State, p.State = StateDeclined, StateDeclined
		case rctx.Err() != nil, errors.Is(err, transfer.ErrInterrupted): // the sender paused or went away; it can go on
			i.State, p.State, p.Error = StatePaused, StatePaused, ""
		default:
			i.State, p.State, i.Error = StateFailed, StateFailed, err.Error()
		}
	})
	if o.OnDone != nil {
		o.OnDone(sess.snapshot(e))
	}
}

// receivedFiles are the paths of the files this run received, without
// folders (Finalize lists every entry).
func receivedFiles(res *transfer.Result) []string {
	if res.Files == nil || len(res.Paths) != len(res.Manifest.Files) {
		return res.Paths
	}
	var out []string
	for _, k := range res.Files {
		out = append(out, res.Paths[k])
	}
	return out
}
