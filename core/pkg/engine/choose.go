package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/wire"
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
	Index int    `json:"index"` // in Answer and FetchMore
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Saved bool   `json:"saved,omitempty"`
}

func sessionFiles(m *manifest.Manifest, left func(int) bool) []SessionFile {
	out := []SessionFile{}
	for i, f := range m.Files {
		if f.Type != "dir" {
			out = append(out, SessionFile{Index: i, Path: f.Path, Size: f.Size, Saved: !left(i)})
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
		return sessionFiles(p.m, func(int) bool { return true }), nil
	}
	s, err := journal.Load(e.cfg.StateDir, sid)
	if err != nil {
		return nil, fmt.Errorf("no files are waiting in session %s", sid)
	}
	return sessionFiles(s.Manifest, func(i int) bool { return slices.Contains(s.Left, i) }), nil
}

// checkFiles refuses a choice that names no file of m.
func checkFiles(m *manifest.Manifest, files []int) error {
	if len(files) == 0 {
		return errors.New("choose at least one file")
	}
	for _, i := range files {
		if i < 0 || i >= len(m.Files) || m.Files[i].Type == "dir" {
			return fmt.Errorf("the transfer has no file %d", i)
		}
	}
	return nil
}

// AnswerFiles accepts only the given files (SessionFile.Index) of a waiting
// transfer.
func (e *Engine) AnswerFiles(session string, files []int) error {
	e.mu.Lock()
	p := e.requests[session]
	e.mu.Unlock()
	if p == nil {
		return ErrNoRequest
	}
	if err := checkFiles(p.m, files); err != nil {
		return err
	}
	return e.answer(session, answer{ok: true, files: files})
}

// accepted reports whether the user already took this very transfer: its
// sender connected again, or was asked for more files.
func (e *Engine) accepted(m *manifest.Manifest) bool {
	s, err := journal.Load(e.cfg.StateDir, m.SessionID)
	if err != nil {
		return false
	}
	old, err1 := manifest.Encode(s.Manifest)
	cur, err2 := manifest.Encode(m)
	return err1 == nil && err2 == nil && bytes.Equal(old, cur)
}

// FetchMore asks the paired sender of a partial transfer for more of its
// files (SessionFile.Index). They arrive like any transfer, so this device
// has to be receiving.
func (e *Engine) FetchMore(ctx context.Context, sid string, files []int) error {
	s, err := journal.Load(e.cfg.StateDir, sid)
	if err != nil || !s.Chose || time.Since(s.Changed) > keepPartial {
		return ErrNotKept
	}
	if err := checkFiles(s.Manifest, files); err != nil {
		return err
	}
	from, ok := e.peers.ByKey(s.Manifest.Sender.Key)
	if !ok || !e.pairedKey(s.Manifest.Sender.Key) {
		return ErrNotKept
	}
	// The choice comes first: the sender may be back before its answer is read.
	before, err := e.rechoose(sid, files)
	if err != nil {
		return err
	}
	if err := e.askRest(ctx, from.ID, sid); err != nil {
		_, undo := e.rechoose(sid, before)
		return errors.Join(err, undo)
	}
	return nil
}

func (e *Engine) rechoose(sid string, files []int) (before []int, err error) {
	j, err := journal.Open(e.cfg.StateDir, sid)
	if err != nil {
		return nil, err
	}
	defer j.Close()
	return j.Chosen(), j.Choose(files)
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
