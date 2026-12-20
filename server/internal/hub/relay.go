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
	opener  *device              // counts its open relays
	peer    string               // the other side's token
	conn    chan *websocket.Conn // this side's connection, once joined
	joined  bool
	joinBy  time.Time
	done    chan struct{} // closed when the relay is dropped
}

// openRelay allocates a relay between d and m.Peer. The relay cannot read
// the manifest, so it trusts the mode the device declares and refuses
// anything but e2e (devices check the same rule themselves).
func (h *Hub) openRelay(ctx context.Context, r *http.Request, d *device, m *proto.RelayOpen) proto.Message {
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
	ready := proto.RelayReady{Session: m.Session, URL: wsURL(r) + "/v1/relay"}
	other := ready
	ready.Token, other.Token = random(), random()
	joinBy := h.now().Add(relayJoinTimeout)
	h.relays[ready.Token] = &relaySide{session: m.Session, opener: d, peer: other.Token, conn: make(chan *websocket.Conn, 1), joinBy: joinBy, done: make(chan struct{})}
	h.relays[other.Token] = &relaySide{session: m.Session, opener: d, peer: ready.Token, conn: make(chan *websocket.Conn, 1), joinBy: joinBy, done: make(chan struct{})}
	d.relays++
	h.mu.Unlock()
	h.log.Info("relay opened", "from", short(d.id), "to", short(to.id))
	send(ctx, to.ws, other, "")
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
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	h.mu.Lock()
	me := h.relays[token]
	var peer *relaySide
	if me != nil {
		peer = h.relays[me.peer]
	}
	if me == nil || peer == nil || me.joined {
		h.mu.Unlock()
		http.Error(w, "unknown or used relay token", http.StatusUnauthorized)
		return
	}
	me.joined = true
	h.mu.Unlock()

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxRelayFrame)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() { // dropped (TTL, admin, the other side) → close
		select {
		case <-me.done:
			ws.Close(websocket.StatusGoingAway, "relay closed")
		case <-ctx.Done():
		}
	}()
	me.conn <- ws
	var other *websocket.Conn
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
		typ, b, err := ws.Read(ctx)
		if err != nil {
			other.Close(websocket.StatusNormalClosure, "")
			return
		}
		if err := other.Write(ctx, typ, b); err != nil {
			return
		}
	}
}
