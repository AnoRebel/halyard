package hub

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/AnoRebel/halyard/core/pkg/proto"
)

// relayJoinTimeout is how long an allocated relay waits for both sides.
const relayJoinTimeout = 30 * time.Second

// relaySide is one device's end of an allocated relay. Frames are
// forwarded one at a time (never queued), so memory per relay is bounded by
// proto.MaxRelayFrame per direction.
type relaySide struct {
	session string
	opener  *device        // counts its open relays
	peer    string         // the other side's token
	conn    chan frameConn // this side's connection, once joined
	joined  bool
	joinBy  time.Time
	done    chan struct{} // closed when the relay is dropped
}

// openRelay allocates a relay between d and m.Peer. The relay cannot read
// the manifest, so it trusts the mode the device declares and refuses
// anything but e2e (devices check the same rule themselves).
func (h *Hub) openRelay(ctx context.Context, d *device, m *proto.RelayOpen) proto.Message {
	if m.Mode != "e2e" {
		h.log.Info("relay refused: not e2e", "device", short(d.id), "mode", m.Mode)
		return errMsg(proto.CodeForbidden, "the relay carries end-to-end encrypted (e2e) sessions only")
	}
	h.mu.Lock()
	to := h.devices[m.Peer]
	if to == nil {
		h.mu.Unlock()
		return errMsg(proto.CodeNotFound, "peer not connected")
	}
	ready := proto.RelayReady{Session: m.Session, URL: d.via.wsBase + "/v1/relay"}
	other := ready
	ready.Token, other.Token = random(), random()
	joinBy := h.now().Add(relayJoinTimeout)
	h.relays[ready.Token] = &relaySide{session: m.Session, opener: d, peer: other.Token, conn: make(chan frameConn, 1), joinBy: joinBy, done: make(chan struct{})}
	h.relays[other.Token] = &relaySide{session: m.Session, opener: d, peer: ready.Token, conn: make(chan frameConn, 1), joinBy: joinBy, done: make(chan struct{})}
	d.relays++
	h.mu.Unlock()
	h.log.Info("relay opened", "from", short(d.id), "to", short(to.id))
	send(ctx, to.conn, other, "")
	return &ready
}

// dropRelayLocked forgets both sides of the relay that has side token k.
func (h *Hub) dropRelayLocked(k string, r *relaySide) {
	for _, t := range []string{k, r.peer} {
		if s := h.relays[t]; s != nil {
			delete(h.relays, t)
			close(s.done)
		}
	}
	if r.opener.relays > 0 {
		r.opener.relays--
	}
}

// serveRelay joins one side of an allocated relay; once both sides are
// there, it forwards binary frames unchanged in both directions until
// either side closes. Bytes are counted, never inspected.
func (h *Hub) serveRelay(w http.ResponseWriter, r *http.Request) {
	me, peer, ok := h.joinRelay(w, r)
	if !ok {
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxRelayFrame)
	h.splice(r.Context(), me, peer, wsConn{ws, websocket.MessageBinary})
}

// joinRelay claims the relay side named by the request's bearer token; on
// failure it has answered the request.
func (h *Hub) joinRelay(w http.ResponseWriter, r *http.Request) (me, peer *relaySide, ok bool) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	h.mu.Lock()
	me = h.relays[token]
	if me != nil {
		peer = h.relays[me.peer]
	}
	if me == nil || peer == nil || me.joined {
		h.mu.Unlock()
		http.Error(w, "unknown or used relay token", http.StatusUnauthorized)
		return nil, nil, false
	}
	me.joined = true
	h.mu.Unlock()
	return me, peer, true
}

// splice forwards conn's frames to the other side until either ends.
func (h *Hub) splice(ctx context.Context, me, peer *relaySide, conn frameConn) {
	token := peer.peer
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { // dropped (TTL, admin, the other side) → close
		select {
		case <-me.done:
			conn.Close("relay closed")
		case <-ctx.Done():
		}
	}()
	me.conn <- conn
	var other frameConn
	select {
	case other = <-peer.conn:
		peer.conn <- other // leave it for the peer's own handler
	case <-me.done:
		return
	case <-ctx.Done():
		return
	}
	defer func() {
		h.mu.Lock()
		if h.relays[token] != nil {
			h.dropRelayLocked(token, me)
		}
		h.mu.Unlock()
	}()
	for {
		b, err := conn.Read(ctx)
		if err != nil {
			other.Close("")
			return
		}
		if err := other.Write(ctx, b); err != nil {
			return
		}
	}
}
