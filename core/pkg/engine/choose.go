package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/wire"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

// A receiver may take only some files of a transfer. It ends as
// StatePartial, and both devices keep it for keepPartial: until then a
// paired receiver can ask for more (FetchMore) on a connection of its own,
// whose session ID is restPrefix and the transfer's. The sender answers "ok"
// and delivers the transfer again, or "refused" with a reason.

const (
	restPrefix  = "rest/1:"
	keepPartial = 7 * 24 * time.Hour
)

// ErrNotKept is returned by FetchMore when the files have to be sent again.
var ErrNotKept = errors.New("the rest of this transfer is no longer available; ask the sender to send it again")

type restRefused struct {
	Reason string `json:"reason"`
}

func isRest(sid []byte) bool { return strings.HasPrefix(string(sid), restPrefix) }

// SessionFile is one file of a received transfer.
type SessionFile struct {
	Index int    `json:"index"` // in transfer.Choice
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Saved bool   `json:"saved,omitempty"`
	Zip   bool   `json:"zip,omitempty"` // LookInside may list its contents
	// SaveAs is its path with the new names given to it and its folders, if any.
	SaveAs string `json:"save_as,omitempty"`
}

// FilesOf lists the files of an offered transfer.
func FilesOf(m *manifest.Manifest) []SessionFile {
	return sessionFiles(m, nil, func(int) bool { return true })
}

func sessionFiles(m *manifest.Manifest, names manifest.Names, left func(int) bool) []SessionFile {
	out := []SessionFile{}
	for i, f := range m.Files {
		if f.Type != "dir" {
			sf := SessionFile{Index: i, Path: f.Path, Size: f.Size, Saved: !left(i),
				Zip: strings.EqualFold(path.Ext(f.Path), ".zip")}
			if to := names.Apply(f.Path); to != f.Path {
				sf.SaveAs = to
			}
			out = append(out, sf)
		}
	}
	return out
}

// Files lists the files of a transfer that waits for an answer, or of an
// unfinished or partial one this device receives.
func (e *Engine) Files(sid string) ([]SessionFile, error) {
	e.mu.Lock()
	p := e.requests[sid]
	e.mu.Unlock()
	if p != nil {
		return FilesOf(p.m), nil
	}
	s, err := journal.Load(e.cfg.StateDir, sid)
	if err != nil {
		return nil, fmt.Errorf("no files are waiting in session %s", sid)
	}
	return sessionFiles(s.Manifest, s.Names, func(i int) bool { return slices.Contains(s.Left, i) }), nil
}

// checkChoice refuses a choice of nothing, or of what m doesn't have.
func checkChoice(m *manifest.Manifest, c transfer.Choice) error {
	if len(c.Files) == 0 && len(c.Zips) == 0 {
		return errors.New("choose at least one file")
	}
	files := slices.Clone(c.Files)
	for _, z := range c.Zips {
		if len(z.Entries) == 0 {
			return errors.New("choose at least one file in the ZIP file")
		}
		files = append(files, z.File)
	}
	for _, i := range files {
		if i < 0 || i >= len(m.Files) || m.Files[i].Type == "dir" {
			return fmt.Errorf("the transfer has no file %d", i)
		}
	}
	return c.Names.Check(m.Files)
}

// look is something to find out about a ZIP file of a transfer from its
// sender, by the goroutine that holds the connection.
type look struct {
	file  int
	check *transfer.ZipChoice // its password and entries; nil: list the contents
	reply chan lookReply      // buffered
}

type lookReply struct {
	entries []zipview.Entry
	err     error
}

func newLook(file int, check *transfer.ZipChoice) *look {
	return &look{file: file, check: check, reply: make(chan lookReply, 1)}
}

func (l *look) do(in transfer.Inside) {
	var r lookReply
	if r.entries, r.err = in.List(l.file); r.err == nil && l.check != nil {
		for _, i := range l.check.Entries {
			if i < 0 || i >= len(r.entries) || r.entries[i].Refused != "" {
				r.err = fmt.Errorf("file %d can't be taken out of the ZIP file", i)
			}
		}
		if r.err == nil {
			r.err = in.CheckPassword(*l.check)
		}
	}
	l.reply <- r
}

func (l *look) wait(ctx context.Context, gone <-chan struct{}) ([]zipview.Entry, error) {
	select {
	case r := <-l.reply:
		return r.entries, r.err
	case <-gone:
		select { // it may have been answered last
		case r := <-l.reply:
			return r.entries, r.err
		default:
			return nil, ErrNoRequest
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// lookTimeout is how long the sender of a partial transfer may take to come
// back for a look into a ZIP file.
const lookTimeout = 30 * time.Second

// LookInside lists the files in a ZIP file (SessionFile.Index) of a transfer
// that waits for an answer, or of a partial one whose sender still keeps it.
// Only the ZIP's own list is fetched for that.
func (e *Engine) LookInside(ctx context.Context, sid string, file int) ([]zipview.Entry, error) {
	e.mu.Lock()
	p := e.requests[sid]
	e.mu.Unlock()
	if p != nil {
		es, err := p.look(ctx, newLook(file, nil))
		return zipFiles(es, nil), err
	}
	if es, taken, err := journal.LoadList(e.cfg.StateDir, sid, file); err == nil {
		return zipFiles(es, taken), nil
	}
	s, from, err := e.keptFrom(sid)
	if err != nil {
		return nil, err
	}
	if err := checkChoice(s.Manifest, transfer.Choice{Files: []int{file}}); err != nil {
		return nil, err
	}
	l := newLook(file, nil)
	e.mu.Lock()
	e.looks[sid] = l
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.looks[sid] == l {
			delete(e.looks, sid)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	if err := e.askRest(ctx, from.ID, sid); err != nil {
		return nil, err
	}
	es, err := l.wait(ctx, nil)
	return zipFiles(es, nil), err
}

func zipFiles(es []zipview.Entry, taken []int) []zipview.Entry {
	out := []zipview.Entry{}
	for _, z := range es {
		z.Saved = slices.Contains(taken, z.Index)
		out = append(out, z)
	}
	return out
}

// AnswerChoice accepts only some files of a waiting transfer. A wrong
// password for a ZIP file is zipview.ErrPassword; the transfer goes on
// waiting then.
func (e *Engine) AnswerChoice(ctx context.Context, session string, c transfer.Choice) error {
	e.mu.Lock()
	p := e.requests[session]
	e.mu.Unlock()
	if p == nil {
		return ErrNoRequest
	}
	if err := checkChoice(p.m, c); err != nil {
		return err
	}
	for _, z := range c.Zips {
		if _, err := p.look(ctx, newLook(z.File, &z)); err != nil {
			return err
		}
	}
	return e.answer(session, answer{ok: true, choice: c})
}

// look has the goroutine that asks do l.
func (p *pending) look(ctx context.Context, l *look) ([]zipview.Entry, error) {
	select {
	case p.looks <- l:
	case <-p.done:
		return nil, ErrNoRequest
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return l.wait(ctx, p.done)
}

// choose decides what to take of an offered transfer: what was decided
// before, what the user answers, or everything.
func (e *Engine) choose(ctx context.Context, sess *session, m *manifest.Manifest, in transfer.Inside, o ReceiveOptions, paired, ask bool) (transfer.Choice, bool) {
	sid := m.SessionID
	if e.accepted(m) {
		e.mu.Lock()
		l, c := e.looks[sid], e.choices[sid]
		delete(e.looks, sid)
		e.mu.Unlock()
		if l != nil {
			l.do(in)
			return transfer.Choice{}, in.Err() == nil // the choice made before stays
		}
		// Asked for later (FetchMore), or before the connection broke. Find
		// a wrong password now, not after everything has arrived.
		if i := slices.IndexFunc(c.Zips, func(z transfer.ZipChoice) bool { return errors.Is(in.CheckPassword(z), zipview.ErrPassword) }); i >= 0 {
			e.mu.Lock()
			sess.info.Error = m.Files[c.Zips[i].File].Path + ": " + zipview.ErrPassword.Error()
			e.mu.Unlock()
			c.Files, c.Zips = append([]int{}, c.Files...), slices.Delete(slices.Clone(c.Zips), i, i+1)
		}
		return c, in.Err() == nil
	}
	var c transfer.Choice
	switch {
	case ask:
		a := e.ask(ctx, sess, m, in, paired)
		if !a.ok {
			return c, false
		}
		c = a.choice
	case o.Choose != nil && in != nil:
		var err error
		if c, err = o.Choose(m, in); err != nil {
			return c, false
		}
	}
	if !c.Empty() {
		e.mu.Lock()
		e.choices[sid] = c
		e.mu.Unlock()
	}
	return c, true
}

// accepted reports whether the user already took this very transfer: its
// sender connected again, or was asked for more files.
func (e *Engine) accepted(m *manifest.Manifest) bool {
	s, err := journal.Load(e.cfg.StateDir, m.SessionID)
	if err != nil || s.Undecided {
		return false
	}
	old, err1 := manifest.Encode(s.Manifest)
	cur, err2 := manifest.Encode(m)
	return err1 == nil && err2 == nil && bytes.Equal(old, cur)
}

// keptFrom returns a transfer some files were left out of, and its sender,
// if they may still be asked for.
func (e *Engine) keptFrom(sid string) (*journal.Saved, peers.Peer, error) {
	s, err := journal.Load(e.cfg.StateDir, sid)
	if err != nil || !s.Chose || time.Since(s.Changed) > keepPartial {
		return nil, peers.Peer{}, ErrNotKept
	}
	from, ok := e.peers.ByKey(s.Manifest.Sender.Key)
	if !ok || !e.pairedKey(s.Manifest.Sender.Key) {
		return nil, peers.Peer{}, ErrNotKept
	}
	return s, from, nil
}

// FetchMore asks the paired sender of a partial transfer for more of its
// files. They arrive like any transfer, so this device has to be receiving.
func (e *Engine) FetchMore(ctx context.Context, sid string, c transfer.Choice) error {
	s, from, err := e.keptFrom(sid)
	if err != nil {
		return err
	}
	if err := checkChoice(s.Manifest, c); err != nil {
		return err
	}
	// The choice comes first: the sender may be back before its answer is read.
	zips := map[int][]int{}
	for _, z := range c.Zips {
		zips[z.File] = z.Entries
	}
	before, err := e.rechoose(sid, c.Files, zips, c.Names)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.choices[sid] = c
	e.mu.Unlock()
	if err := e.askRest(ctx, from.ID, sid); err != nil {
		e.mu.Lock()
		delete(e.choices, sid)
		e.mu.Unlock()
		_, undo := e.rechoose(sid, before, nil, nil) // new names may stay: they are shown the next time
		return errors.Join(err, undo)
	}
	return nil
}

func (e *Engine) rechoose(sid string, files []int, zips map[int][]int, names manifest.Names) (before []int, err error) {
	j, err := journal.Open(e.cfg.StateDir, sid)
	if err != nil {
		return nil, err
	}
	defer j.Close()
	if len(names) > 0 {
		if err := j.Rename(names); err != nil {
			return nil, err
		}
	}
	return j.Chosen(), j.Choose(files, zips)
}

func (e *Engine) askRest(ctx context.Context, id, sid string) error {
	p, err := e.peers.Find(id)
	if err != nil {
		return err
	}
	conn, _, err := e.dialPaired(ctx, p, "", []byte(restPrefix+sid))
	if err != nil {
		return err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	f, err := wire.New(conn).Recv()
	if err != nil {
		return errors.Join(ErrNotKept, err) // an older version hangs up
	}
	if f.Kind == "ok" {
		return nil
	}
	var r restRefused
	if f.Kind == "refused" && f.Decode(&r) == nil && r.Reason == "busy" {
		return errors.New("the sender is still sending this transfer to other devices; try again later")
	}
	return ErrNotKept
}

// answerRest delivers a partial transfer again to a recipient that asks.
func (e *Engine) answerRest(ctx context.Context, conn net.Conn, sid string, peer secure.Peer) {
	c := wire.New(conn)
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	refuse := func(why string) { c.Send("refused", restRefused{Reason: why}) }
	targets, err := e.loadTargets(sid)
	t, ok := targets[peer.ID]
	if err != nil || !ok || !t.kept() {
		refuse("gone")
		return
	}
	s, err := transfer.LoadOutbox(e.cfg.StateDir, sid, e.codec)
	if err != nil {
		refuse("gone")
		return
	}
	t.Done = false
	targets[peer.ID] = t
	if _, err := e.startSend(ctx, s, targets); err != nil {
		refuse("busy")
		return
	}
	c.Send("ok", struct{}{})
}

// kept reports whether the recipient took only some files, not long ago.
func (t targetState) kept() bool {
	return !t.Partial.IsZero() && time.Since(t.Partial) < keepPartial
}

func (e *Engine) loadTargets(sid string) (map[string]targetState, error) {
	b, err := os.ReadFile(transfer.OutboxFile(e.cfg.StateDir, sid, "targets.json"))
	if err != nil {
		return nil, err
	}
	targets := map[string]targetState{}
	return targets, json.Unmarshal(b, &targets)
}

// forgetPartial deletes what is kept of a partial transfer; received files
// stay. It reports whether there was one.
func (e *Engine) forgetPartial(sid string) bool {
	if s, err := journal.Load(e.cfg.StateDir, sid); err == nil && s.Partial {
		return journal.Discard(e.cfg.StateDir, sid) == nil
	}
	targets, err := e.loadTargets(sid)
	if err != nil || !allDone(targets) {
		return false
	}
	return transfer.RemoveOutbox(e.cfg.StateDir, sid) == nil
}

func allDone(targets map[string]targetState) bool {
	for _, t := range targets {
		if !t.Done {
			return false
		}
	}
	return true
}

func anyKept(targets map[string]targetState) bool {
	for _, t := range targets {
		if t.kept() {
			return true
		}
	}
	return false
}
