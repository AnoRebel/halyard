package hub

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"

	"github.com/AnoRebel/halyard/core/pkg/proto"
)

// relayJoinTimeout is how long an allocated relay waits for both sides.
const relayJoinTimeout = 30 * time.Second

// relaySide is one device's end of an allocated relay. Frames are
// forwarded one at a time (never queued), so memory per relay is bounded by
// proto.MaxRelayFrame per direction.
type relaySide struct {
	session string
	opener  string        // ID of the device that opened it (quota)
	dev, ip string        // whose bytes this side carries (quota)
	used    *atomic.Int64 // bytes through the relay, both sides (quota)
	bw      *rate.Limiter // bandwidth of this side; nil = unlimited
	opened  time.Time
	reason  string         // why it was dropped, for the devices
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
		h.log.Info("relay refused: not e2e", "device", d.logID(), "mode", m.Mode)
		return errMsg(proto.CodeForbidden, "the relay carries end-to-end encrypted (e2e) sessions only")
	}
	refuse := func(err error) proto.Message {
		if q, ok := err.(quotaError); ok {
			return errMsg(proto.CodeQuota, q.msg)
		}
		return errMsg(proto.CodeBadRequest, "server error")
	}
	if err := h.checkDay(ctx, d.id, d.via.ip); err != nil {
		return refuse(err)
	}
	if m.Peer == d.id {
		return errMsg(proto.CodeBadRequest, "a device can't relay to itself")
	}
	h.mu.Lock()
	to := h.devices[m.Peer]
	if to == nil {
		h.mu.Unlock()
		return errMsg(proto.CodeNotFound, "peer not connected")
	}
	if err := h.checkConcurrentLocked(d); err != nil {
		h.mu.Unlock()
		return refuse(err)
	}
	ready := proto.RelayReady{Session: m.Session, URL: d.via.wsBase + "/v1/relay"}
	other := ready
	ready.Token, other.Token = random(), random()
	now := h.now()
	used := new(atomic.Int64)
	side := func(dev *device, peer string) *relaySide {
		return &relaySide{session: m.Session, opener: d.id, dev: dev.usageID(), ip: dev.via.ip, used: used, bw: h.bandwidth(),
			opened: now, peer: peer, conn: make(chan frameConn, 1), joinBy: now.Add(relayJoinTimeout), done: make(chan struct{})}
	}
	h.relays[ready.Token] = side(d, other.Token)
	h.relays[other.Token] = side(to, ready.Token)
	h.mu.Unlock()
	h.log.Info("relay opened", "from", d.logID(), "to", to.logID())
	send(ctx, to.conn, other, "")
	return &ready
}

// dropRelayLocked forgets both sides of the relay that has side token k,
// telling the devices why (reason "" = a normal end).
func (h *Hub) dropRelayLocked(k string, r *relaySide, reason string) {
	joined, anon, found := true, false, false
	for _, t := range []string{k, r.peer} {
		if s := h.relays[t]; s != nil {
			delete(h.relays, t)
			s.reason = reason
			close(s.done)
			joined, anon, found = joined && s.joined, anon || s.dev == "", true
		}
	}
	if found {
		h.countSession("relay", "e2e", relayResult(joined, reason), r.used.Load(), h.now().Sub(r.opened), anon)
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
			conn.Close(me.reason)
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
			h.dropRelayLocked(token, me, "")
		}
		h.mu.Unlock()
	}()
	for {
		b, err := conn.Read(ctx)
		if err != nil {
			// The relay may have been dropped with a reason (quota, TTL,
			// admin): pass it on, so the other device doesn't take a bare
			// close for a dropped network and retry.
			h.mu.Lock()
			reason := peer.reason
			h.mu.Unlock()
			other.Close(reason)
			return
		}
		if err := h.charge(ctx, me, len(b)); err != nil {
			if q, ok := err.(quotaError); ok {
				h.log.Info("relay closed: quota", "device", me.dev, "limit", q.msg)
				h.mu.Lock()
				if h.relays[token] != nil {
					h.dropRelayLocked(token, me, q.Error()) // both sides get the reason before any close
				}
				h.mu.Unlock()
				other.Close(q.Error()) // the reader first: a close waits for the peer's answer
				conn.Close(q.Error())
			}
			return
		}
		if err := other.Write(ctx, b); err != nil {
			return
		}
	}
}
