package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/grants"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Remote directory access runs on its own connection: the handshake's
// session ID is fs/1:<mode>:<random>, then remotefs requests (see the
// developer guide's protocol page). Every request checks the grant again,
// so a revoked grant stops a session at its next request.
const fsPrefix = "fs/1:"

func isFS(sid []byte) bool { return strings.HasPrefix(string(sid), fsPrefix) }

func fsMode(sid []byte) (secure.Mode, bool) {
	m, _, ok := strings.Cut(strings.TrimPrefix(string(sid), fsPrefix), ":")
	mode, err := secure.ParseMode(m)
	return mode, ok && err == nil && mode != secure.ModeNone
}

// Grants is the store of directories this device lets other devices reach.
func (e *Engine) Grants() *grants.Store { return e.grants }

func (e *Engine) answerFS(ctx context.Context, conn net.Conn, tr transport.Transport, sid []byte, peer secure.Peer) {
	mode, ok := fsMode(sid)
	if !ok || mode.CheckPath(tr.Relay()) != nil {
		return
	}
	conn.SetDeadline(time.Time{})
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	s := &remotefs.Server{
		Params: e.cfg.Chunking,
		Roots: func() ([]remotefs.Root, error) {
			gs, err := e.grants.For(peer.ID)
			rs := make([]remotefs.Root, 0, len(gs))
			for _, g := range gs {
				r := remotefs.Root{Grant: g.ID, Name: g.Name(), Write: g.Write}
				if g.Expires != nil {
					r.Expires = g.Expires.Unix()
				}
				rs = append(rs, r)
			}
			return rs, err
		},
		Open: func(grant string, write bool) (*remotefs.Dir, error) {
			g, err := e.grants.Check(peer.ID, grant, write)
			if err != nil {
				return nil, err
			}
			return remotefs.OpenDir(g.Root)
		},
		Audit: func(op, grant, path string, err error) {
			ev := events.Event{Kind: events.Audit, Peer: peer.ID, Path: tr.Name(), Op: op, Grant: grant, File: path}
			if err != nil {
				ev.Error = err.Error()
			}
			e.events.Emit(ev)
		},
	}
	s.Serve(conn, mode, peer.PairKey, sid)
}

// OpenRemote connects to a paired device (or a one-shot code peer) for
// remote directory access. addr pins the connection; empty tries the
// device's known addresses. Close the client when done.
func (e *Engine) OpenRemote(ctx context.Context, peerRef, addr string, mode secure.Mode) (*remotefs.Client, error) {
	if mode == secure.ModeNone {
		return nil, errors.New("remote directory access needs encryption (e2e or transport)")
	}
	p, err := e.peers.Find(peerRef)
	if err != nil {
		return nil, err
	}
	addrs := []string{addr}
	if addr == "" {
		addrs = e.candidates(ctx, p)
	}
	dctx, cancel := context.WithTimeout(ctx, DialTimeout*2)
	defer cancel()
	conn, _, _, err := e.dialAny(dctx, addrs, mode)
	if err != nil {
		return nil, err
	}
	var r [12]byte
	rand.Read(r[:])
	sid := []byte(fsPrefix + string(mode) + ":" + hex.EncodeToString(r[:]))
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	peer, err := secure.Initiate(conn, e.id, sid, p.Key)
	if err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	c, err := remotefs.NewClient(conn, mode, peer.PairKey, sid)
	if err != nil {
		conn.Close()
		return nil, err
	}
	c.Params = e.cfg.Chunking
	return c, nil
}
