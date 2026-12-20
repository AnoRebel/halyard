// Package hub is the rendezvous and signaling service of halyard-server
// (protocol: core/pkg/proto). It knows devices by ID and forwards signals
// between them; it never reads or logs signal data or relayed bytes.
package hub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// Ticket lifetimes: default, and the bounds a request is clamped to.
const (
	ticketTTL    = 10 * time.Minute
	ticketTTLMin = time.Minute
	ticketTTLMax = time.Hour
)

// authTimeout bounds the challenge/auth exchange.
const authTimeout = 10 * time.Second

// Hub holds connected devices, tickets, and relays.
type Hub struct {
	cfg   config.Config
	store *store.Store
	log   *slog.Logger
	now   func() time.Time

	mu      sync.Mutex
	devices map[string]*device // by device ID, while connected
	tickets map[string]ticket
	relays  map[string]*relaySide // by join token
}

type device struct {
	id        string
	key       ed25519.PublicKey
	ws        *websocket.Conn
	endpoints []string
	relays    int // open relays (quota)
}

type ticket struct {
	device  string
	expires time.Time
}

// New returns a hub.
func New(cfg config.Config, st *store.Store, log *slog.Logger) *Hub {
	return &Hub{cfg: cfg, store: st, log: log, now: time.Now,
		devices: map[string]*device{}, tickets: map[string]ticket{}, relays: map[string]*relaySide{}}
}

// Register adds the hub's routes to mux.
func (h *Hub) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/ws", h.serveWS)
	mux.HandleFunc("GET /v1/relay", h.serveRelay)
}

// Run removes expired tickets and unjoined relays until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.Expire()
		}
	}
}

// Expire removes expired tickets and relays nobody joined in time.
func (h *Hub) Expire() {
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, t := range h.tickets {
		if now.After(t.expires) {
			delete(h.tickets, k)
		}
	}
	for k, r := range h.relays {
		if !r.joined && now.After(r.joinBy) {
			h.dropRelayLocked(k, r)
		}
	}
}

// Close disconnects every device.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, d := range h.devices {
		d.ws.CloseNow()
	}
}

func random() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// short shortens a device ID for logs.
func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func send(ctx context.Context, ws *websocket.Conn, m proto.Message, id string) error {
	b, err := proto.Encode(m, id)
	if err != nil {
		return err
	}
	return ws.Write(ctx, websocket.MessageText, b)
}

func errMsg(code, msg string) *proto.Error { return &proto.Error{Code: code, Message: msg} }

// wsURL is the WebSocket base URL clients reached this server at.
func wsURL(r *http.Request) string {
	scheme := "ws"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "wss"
	}
	return scheme + "://" + r.Host
}

// stunAddr is the STUN address to announce: the host clients used, on the
// STUN port.
func (h *Hub) stunAddr(r *http.Request) string {
	if h.cfg.STUNListen == "" {
		return ""
	}
	_, port, err := net.SplitHostPort(h.cfg.STUNListen)
	if err != nil {
		return ""
	}
	host := r.Host
	if hh, _, err := net.SplitHostPort(r.Host); err == nil {
		host = hh
	}
	return net.JoinHostPort(host, port)
}

func (h *Hub) serveWS(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // browsers on other origins; auth is by key
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxMessage)
	ctx := r.Context()

	d, err := h.authenticate(ctx, r, ws)
	if err != nil || d == nil {
		return
	}
	defer h.disconnect(d)
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		env, m, err := proto.Decode(b)
		if err != nil {
			send(ctx, ws, errMsg(proto.CodeBadRequest, err.Error()), env.ID)
			continue
		}
		if reply := h.handle(ctx, r, d, m); reply != nil {
			send(ctx, ws, reply, env.ID)
		}
	}
}

// authenticate runs challenge → auth → welcome; nil means refused (the
// reason was sent).
func (h *Hub) authenticate(ctx context.Context, r *http.Request, ws *websocket.Conn) (*device, error) {
	actx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	nonce := make([]byte, 32)
	rand.Read(nonce)
	if err := send(actx, ws, proto.Challenge{Nonce: nonce, TokenRequired: h.cfg.Token != ""}, ""); err != nil {
		return nil, err
	}
	_, b, err := ws.Read(actx)
	if err != nil {
		return nil, err
	}
	_, m, err := proto.Decode(b)
	a, ok := m.(*proto.Auth)
	refuse := func(code, msg string) (*device, error) {
		send(actx, ws, errMsg(code, msg), "")
		ws.Close(websocket.StatusPolicyViolation, msg)
		return nil, nil
	}
	switch {
	case err != nil && err == proto.ErrVersion:
		return refuse(proto.CodeVersion, "unsupported protocol version")
	case err != nil || !ok:
		return refuse(proto.CodeBadRequest, "expected auth")
	case len(a.Key) != ed25519.PublicKeySize || !ed25519.Verify(a.Key, append([]byte(proto.AuthLabel), nonce...), a.Sig):
		return refuse(proto.CodeUnauthorized, "bad signature")
	case h.cfg.Token != "" && a.Token != h.cfg.Token:
		return refuse(proto.CodeUnauthorized, "instance token required")
	}
	id := identity.IDOf(a.Key)
	if banned, err := h.store.Banned(ctx, id); err != nil {
		return refuse(proto.CodeBadRequest, "server error")
	} else if banned {
		h.log.Info("refused banned device", "device", short(id))
		return refuse(proto.CodeForbidden, "this device is banned on this server")
	}
	d := &device{id: id, key: a.Key, ws: ws}
	h.mu.Lock()
	if old := h.devices[id]; old != nil { // the same device reconnected
		old.ws.Close(websocket.StatusNormalClosure, "replaced by a new connection")
	}
	h.devices[id] = d
	h.mu.Unlock()
	h.log.Info("device connected", "device", short(id))
	return d, send(ctx, ws, proto.Welcome{DeviceID: id, STUN: h.stunAddr(r)}, "")
}

func (h *Hub) disconnect(d *device) {
	h.mu.Lock()
	if h.devices[d.id] == d {
		delete(h.devices, d.id)
	}
	h.mu.Unlock()
	h.log.Info("device disconnected", "device", short(d.id))
}

func (h *Hub) peerLocked(id string) proto.Message {
	d := h.devices[id]
	if d == nil {
		return errMsg(proto.CodeNotFound, "device not connected")
	}
	return &proto.Peer{DeviceID: d.id, Key: d.key, Online: true, Endpoints: d.endpoints}
}

func (h *Hub) handle(ctx context.Context, r *http.Request, d *device, m proto.Message) proto.Message {
	switch m := m.(type) {
	case *proto.Register:
		h.mu.Lock()
		defer h.mu.Unlock()
		d.endpoints = m.Endpoints
		return h.peerLocked(d.id)
	case *proto.Lookup:
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.peerLocked(m.DeviceID)
	case *proto.TicketIssue:
		ttl := ticketTTL
		if m.TTLSeconds > 0 {
			ttl = min(max(time.Duration(m.TTLSeconds)*time.Second, ticketTTLMin), ticketTTLMax)
		}
		t := proto.Ticket{Ticket: random(), Expires: h.now().Add(ttl).UTC().Truncate(time.Second)}
		h.mu.Lock()
		h.tickets[t.Ticket] = ticket{device: d.id, expires: t.Expires}
		h.mu.Unlock()
		return &t
	case *proto.TicketRedeem:
		h.mu.Lock()
		defer h.mu.Unlock()
		t, ok := h.tickets[m.Ticket]
		if !ok || h.now().After(t.expires) {
			return errMsg(proto.CodeNotFound, "unknown or expired ticket")
		}
		return h.peerLocked(t.device)
	case *proto.Signal:
		h.mu.Lock()
		to := h.devices[m.To]
		h.mu.Unlock()
		if to == nil {
			return errMsg(proto.CodeNotFound, "device not connected")
		}
		m.From = d.id
		// Only metadata is logged: never m.Data.
		h.log.Debug("signal", "kind", m.Kind, "from", short(d.id), "to", short(m.To))
		send(ctx, to.ws, m, "")
		return nil
	case *proto.RelayOpen:
		return h.openRelay(ctx, r, d, m)
	}
	return errMsg(proto.CodeBadRequest, "unexpected "+proto.Type(m))
}
