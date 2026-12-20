// Package rvstub is a minimal rendezvous server for tests, built on
// core/pkg/proto. It is not halyard-server: no quotas, persistence, or STUN.
package rvstub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/proto"
)

// Options configure a stub; they are fixed once it runs.
type Options struct {
	Token string // instance token devices must present; "" = none
	STUN  string // announced in welcome
}

// Server is a running stub.
type Server struct {
	Options

	srv *httptest.Server

	mu      sync.Mutex
	devices map[string]*device // by device ID, while connected
	tickets map[string]ticket
	relays  map[string]*relaySide // by token
	carried [][]byte              // every relayed frame, for tests
}

// relaySide is one device's end of an allocated relay.
type relaySide struct {
	peer string               // the other side's token
	ws   chan *websocket.Conn // this side's connection, once joined
	done chan struct{}        // closed when the splice ends
}

type device struct {
	id         string
	key        ed25519.PublicKey
	ws         *websocket.Conn
	endpoints  []string
	transports []string
}

type ticket struct {
	id      string
	expires time.Time
}

// New starts a stub; Close stops it.
func New(o Options) *Server {
	s := &Server{Options: o, devices: map[string]*device{}, tickets: map[string]ticket{}, relays: map[string]*relaySide{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/ws", s.serveWS)
	mux.HandleFunc("/v1/relay", s.serveRelay)
	s.srv = httptest.NewServer(mux)
	return s
}

// URL is the control WebSocket URL.
func (s *Server) URL() string { return "ws" + strings.TrimPrefix(s.srv.URL, "http") + "/v1/ws" }

// Close stops the server and drops every device connection (httptest
// does not close hijacked WebSocket connections itself).
func (s *Server) Close() {
	s.mu.Lock()
	for _, d := range s.devices {
		d.ws.CloseNow()
	}
	s.mu.Unlock()
	s.srv.Close()
}

func random() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func send(ctx context.Context, ws *websocket.Conn, m proto.Message, id string) error {
	b, err := proto.Encode(m, id)
	if err != nil {
		return err
	}
	return ws.Write(ctx, websocket.MessageText, b)
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxMessage)
	ctx := r.Context()

	nonce := make([]byte, 32)
	rand.Read(nonce)
	send(ctx, ws, proto.Challenge{Nonce: nonce, TokenRequired: s.Token != ""}, "")
	_, b, err := ws.Read(ctx)
	if err != nil {
		return
	}
	_, m, err := proto.Decode(b)
	a, ok := m.(*proto.Auth)
	switch {
	case err != nil || !ok:
		send(ctx, ws, proto.Error{Code: proto.CodeBadRequest, Message: "expected auth"}, "")
		return
	case len(a.Key) != ed25519.PublicKeySize || !ed25519.Verify(a.Key, append([]byte(proto.AuthLabel), nonce...), a.Sig):
		send(ctx, ws, proto.Error{Code: proto.CodeUnauthorized, Message: "bad signature"}, "")
		return
	case s.Token != "" && a.Token != s.Token:
		send(ctx, ws, proto.Error{Code: proto.CodeUnauthorized, Message: "instance token required"}, "")
		return
	}
	d := &device{id: identity.IDOf(a.Key), key: a.Key, ws: ws}
	s.mu.Lock()
	s.devices[d.id] = d
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.devices[d.id] == d {
			delete(s.devices, d.id)
		}
		s.mu.Unlock()
	}()
	send(ctx, ws, proto.Welcome{DeviceID: d.id, STUN: s.STUN}, "")

	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		env, m, err := proto.Decode(b)
		if err != nil {
			send(ctx, ws, proto.Error{Code: proto.CodeBadRequest, Message: err.Error()}, env.ID)
			continue
		}
		reply, err := s.handle(ctx, d, m)
		if err != nil {
			send(ctx, ws, proto.Error{Code: proto.CodeBadRequest, Message: err.Error()}, env.ID)
		} else if reply != nil {
			send(ctx, ws, reply, env.ID)
		}
	}
}

func (s *Server) peer(id string) (proto.Message, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.devices[id]
	if d == nil {
		return proto.Error{Code: proto.CodeNotFound, Message: "device not connected"}, false
	}
	return &proto.Peer{DeviceID: d.id, Key: d.key, Online: true, Endpoints: d.endpoints, Transports: d.transports}, true
}

func (s *Server) handle(ctx context.Context, d *device, m proto.Message) (proto.Message, error) {
	switch m := m.(type) {
	case *proto.Register:
		s.mu.Lock()
		d.endpoints, d.transports = m.Endpoints, m.Transports
		s.mu.Unlock()
		p, _ := s.peer(d.id)
		return p, nil
	case *proto.Lookup:
		p, _ := s.peer(m.DeviceID)
		return p, nil
	case *proto.TicketIssue:
		t := proto.Ticket{Ticket: random(), Expires: time.Now().Add(10 * time.Minute).UTC().Truncate(time.Second)}
		s.mu.Lock()
		if m.Code { // a short numeric code slot
			t.Ticket = strconv.Itoa(len(s.tickets) + 1)
		}
		s.tickets[t.Ticket] = ticket{d.id, t.Expires}
		s.mu.Unlock()
		return &t, nil
	case *proto.TicketRedeem:
		s.mu.Lock()
		t, ok := s.tickets[m.Ticket]
		s.mu.Unlock()
		if !ok || time.Now().After(t.expires) {
			return proto.Error{Code: proto.CodeNotFound, Message: "unknown or expired ticket"}, nil
		}
		p, _ := s.peer(t.id)
		return p, nil
	case *proto.Signal:
		s.mu.Lock()
		to := s.devices[m.To]
		s.mu.Unlock()
		if to != nil {
			m.From = d.id
			send(ctx, to.ws, m, "")
		}
		return nil, nil
	case *proto.RelayOpen:
		if m.Mode != "e2e" {
			return proto.Error{Code: proto.CodeForbidden, Message: "relay carries e2e sessions only"}, nil
		}
		s.mu.Lock()
		to := s.devices[m.Peer]
		s.mu.Unlock()
		if to == nil {
			return proto.Error{Code: proto.CodeNotFound, Message: "peer not connected"}, nil
		}
		ready := proto.RelayReady{Session: m.Session, URL: strings.TrimSuffix(s.URL(), "/ws") + "/relay"}
		other := ready
		ready.Token, other.Token = random(), random()
		s.mu.Lock()
		s.relays[ready.Token] = &relaySide{peer: other.Token, ws: make(chan *websocket.Conn, 1), done: make(chan struct{})}
		s.relays[other.Token] = &relaySide{peer: ready.Token, ws: make(chan *websocket.Conn, 1), done: make(chan struct{})}
		s.mu.Unlock()
		send(ctx, to.ws, other, "")
		return &ready, nil
	}
	return proto.Error{Code: proto.CodeBadRequest, Message: "unexpected " + proto.Type(m)}, nil
}

// Carried returns every frame the relay forwarded.
func (s *Server) Carried() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.carried...)
}

// serveRelay joins one side of an allocated relay; once both sides are
// there, it forwards binary frames unchanged in both directions.
func (s *Server) serveRelay(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	me := s.relays[token]
	var peer *relaySide
	if me != nil {
		peer = s.relays[me.peer]
	}
	s.mu.Unlock()
	if me == nil || peer == nil {
		http.Error(w, "unknown relay token", http.StatusUnauthorized)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxRelayFrame)
	s.mu.Lock()
	s.devices["relay:"+token] = &device{ws: ws} // closed with the server
	s.mu.Unlock()
	me.ws <- ws
	var other *websocket.Conn
	select {
	case other = <-peer.ws:
		peer.ws <- other // leave it for the peer's own handler
	case <-r.Context().Done():
		return
	}
	// Forward this side's frames to the other side, in order.
	for {
		typ, b, err := ws.Read(r.Context())
		if err != nil {
			other.Close(websocket.StatusNormalClosure, "")
			return
		}
		s.mu.Lock()
		s.carried = append(s.carried, b)
		s.mu.Unlock()
		if other.Write(r.Context(), typ, b) != nil {
			return
		}
	}
}
