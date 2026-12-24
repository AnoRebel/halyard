package engine

import (
	"context"
	"crypto/ed25519"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transport"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// lanePrefix starts the handshake session ID of a session's extra
// connections: "lane/1:" and the session's ID.
const lanePrefix = "lane/1:"

func isLane(sid []byte) bool { return strings.HasPrefix(string(sid), lanePrefix) }

type laneHost struct {
	key  ed25519.PublicKey // only the session's sender may add lanes
	join func(*wire.Conn)
}

// lane returns how to join the running receive that sid names, if key is its
// sender.
func (e *Engine) lane(sid []byte, key ed25519.PublicKey) func(*wire.Conn) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if h := e.lanes[strings.TrimPrefix(string(sid), lanePrefix)]; h != nil && h.key.Equal(key) {
		return h.join
	}
	return nil
}

func (e *Engine) takeLanes(sid string, key ed25519.PublicKey, join func(*wire.Conn)) (leave func()) {
	h := &laneHost{key, join}
	e.mu.Lock()
	e.lanes[sid] = h
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		if e.lanes[sid] == h {
			delete(e.lanes, sid)
		}
		e.mu.Unlock()
	}
}

// dialLane opens another connection to addr for session sid.
func (e *Engine) dialLane(ctx context.Context, q *transport.QUIC, addr, sid string, key ed25519.PublicKey) (*wire.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	conn, err := q.Dial(dctx, addr)
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	if _, err := secure.Initiate(conn, e.id, []byte(lanePrefix+sid), key); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	context.AfterFunc(ctx, func() { conn.Close() })
	e.followNetwork(ctx, conn)
	return wire.New(conn), nil
}
