package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/themes"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Theme sync: paired devices that both turned it on exchange their custom
// themes (core/pkg/themes) on a connection of their own, themes/1:e2e:<hex>.
// The caller sends its doc; the other device merges it and answers with
// the result, which the caller merges back. Each device runs it when its
// themes change and every few minutes.
const themesPrefix = "themes/1:"

func isThemes(sid []byte) bool { return strings.HasPrefix(string(sid), themesPrefix) }

// themesMsg is the request (Doc, and whether the caller syncs its theme
// choice) and the answer (Doc).
type themesMsg struct {
	Doc    themes.Doc `json:"doc"`
	Active bool       `json:"active,omitempty"`
}

// Themes is this device's theme store.
func (e *Engine) Themes() *themes.Store { return e.themes }

// ThemesChanged asks for a theme sync soon (AutoSync runs it).
func (e *Engine) ThemesChanged() {
	select {
	case e.themeKick <- struct{}{}:
	default:
	}
}

func (e *Engine) answerThemes(ctx context.Context, conn net.Conn, tr transport.Transport, sid []byte, peer secure.Peer) {
	if !strings.HasPrefix(string(sid), themesPrefix+string(secure.ModeE2E)+":") || secure.ModeE2E.CheckPath(tr.Relay()) != nil {
		return
	}
	conn.SetDeadline(time.Now().Add(time.Minute))
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	s := &remotefs.Server{
		Roots: func() ([]remotefs.Root, error) { return nil, remotefs.ErrDenied },
		Open:  func(string, bool) (*remotefs.Dir, error) { return nil, remotefs.ErrDenied },
		Custom: func(kind string, extra json.RawMessage) (any, error) {
			set, _, err := e.themes.Get()
			if err != nil || kind != "themes" || !set.Sync {
				return nil, remotefs.ErrDenied
			}
			var m themesMsg
			if json.Unmarshal(extra, &m) != nil {
				return nil, remotefs.ErrInvalid
			}
			doc, changed, err := e.themes.Merge(m.Doc, m.Active && set.SyncActive)
			if err != nil {
				return nil, err
			}
			if changed {
				e.events.Emit(events.Event{Kind: events.Themes, Peer: peer.ID})
			}
			return doc, nil
		},
	}
	s.Serve(conn, secure.ModeE2E, peer.PairKey, sid)
}

// SyncThemes exchanges themes with every paired device that can be
// reached and has theme sync on. It reports whether this device's themes
// changed. Nothing happens while theme sync is off here.
func (e *Engine) SyncThemes(ctx context.Context) (bool, error) {
	set, _, err := e.themes.Get()
	if err != nil || !set.Sync {
		return false, err
	}
	ps, err := e.peers.List()
	if err != nil {
		return false, err
	}
	changed := false
	var errs []error
	for _, p := range ps {
		_, doc, err := e.themes.Get()
		if err != nil {
			return changed, err
		}
		if !set.SyncActive {
			doc.Active = nil
		}
		var r [8]byte
		rand.Read(r[:])
		sid := []byte(themesPrefix + string(secure.ModeE2E) + ":" + hex.EncodeToString(r[:]))
		conn, sp, err := e.dialPaired(ctx, p, "", sid)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		var got themes.Doc
		c, err := remotefs.NewClient(conn, secure.ModeE2E, sp.PairKey, sid)
		if err == nil {
			err = c.Call("themes", themesMsg{Doc: doc, Active: set.SyncActive}, &got)
		}
		conn.Close()
		if errors.Is(err, remotefs.ErrDenied) {
			continue // theme sync is off there
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		_, ch, err := e.themes.Merge(got, set.SyncActive)
		if err != nil {
			return changed, err
		}
		changed = changed || ch
	}
	if changed {
		e.events.Emit(events.Event{Kind: events.Themes})
	}
	return changed, errors.Join(errs...)
}

// themeLoop runs SyncThemes when asked and every interval, until ctx ends.
func (e *Engine) themeLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		e.SyncThemes(ctx)
		select {
		case <-ctx.Done():
			return
		case <-e.themeKick:
		case <-t.C:
		}
	}
}
