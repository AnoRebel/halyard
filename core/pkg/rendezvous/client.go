// Package rendezvous is the device side of the rendezvous protocol (see
// core/pkg/proto): authenticate to a halyard-server, register, look up
// devices, use tickets, exchange signaling, and allocate relays.
package rendezvous

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"

	"github.com/coder/websocket"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// ServerError is an error message from the server.
type ServerError struct{ Code, Message string }

func (e *ServerError) Error() string {
	if e.Message == "" {
		return "rendezvous: " + e.Code
	}
	return "rendezvous: " + e.Code + ": " + e.Message
}

// ErrClosed is returned once the connection to the server is gone.
var ErrClosed = errors.New("rendezvous: connection closed")

// Client is an authenticated connection to a rendezvous server.
type Client struct {
	ws       *websocket.Conn
	deviceID string
	stun     string

	mu      sync.Mutex
	nextID  int
	pending map[string]chan proto.Message
	err     error // why the connection ended

	signals map[string]chan proto.Signal // by kind
	relays  chan proto.RelayReady
	done    chan struct{}
}

// Dial connects to url (wss://SERVER/v1/ws) and authenticates as self.
// token is the instance token, needed only if the server requires one.
func Dial(ctx context.Context, url string, self identity.Identity, token string) (*Client, error) {
	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{}})
	if err != nil {
		return nil, fmt.Errorf("rendezvous: %w", err)
	}
	ws.SetReadLimit(proto.MaxMessage)
	fail := func(err error) (*Client, error) {
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil, err
	}
	m, err := read(ctx, ws)
	if err != nil {
		return fail(err)
	}
	ch, ok := m.(*proto.Challenge)
	if !ok {
		return fail(fmt.Errorf("rendezvous: expected challenge, got %s", proto.Type(m)))
	}
	if ch.TokenRequired && token == "" {
		return fail(&ServerError{proto.CodeUnauthorized, "this server needs an instance token"})
	}
	sig := self.Sign(append([]byte(proto.AuthLabel), ch.Nonce...))
	if err := write(ctx, ws, proto.Auth{Key: self.Public(), Sig: sig, Token: token}, ""); err != nil {
		return fail(err)
	}
	m, err = read(ctx, ws)
	if err != nil {
		return fail(err)
	}
	w, ok := m.(*proto.Welcome)
	if !ok {
		return fail(fmt.Errorf("rendezvous: expected welcome, got %s", proto.Type(m)))
	}
	if w.DeviceID != self.ID() {
		return fail(fmt.Errorf("rendezvous: server named this device %q", w.DeviceID))
	}
	c := &Client{ws: ws, deviceID: w.DeviceID, stun: w.STUN, pending: map[string]chan proto.Message{},
		signals: map[string]chan proto.Signal{}, relays: make(chan proto.RelayReady, 16), done: make(chan struct{})}
	for _, k := range []string{proto.SignalOffer, proto.SignalAnswer, proto.SignalCandidate, proto.SignalPunch} {
		c.signals[k] = make(chan proto.Signal, 64)
	}
	go c.readLoop()
	return c, nil
}

func read(ctx context.Context, ws *websocket.Conn) (proto.Message, error) {
	typ, b, err := ws.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("rendezvous: %w", err)
	}
	if typ != websocket.MessageText {
		return nil, errors.New("rendezvous: binary frame on the control connection")
	}
	_, m, err := proto.Decode(b)
	if err != nil {
		return nil, err
	}
	if e, ok := m.(*proto.Error); ok {
		return nil, &ServerError{e.Code, e.Message}
	}
	return m, nil
}

func write(ctx context.Context, ws *websocket.Conn, m proto.Message, id string) error {
	b, err := proto.Encode(m, id)
	if err != nil {
		return err
	}
	return ws.Write(ctx, websocket.MessageText, b)
}

func (c *Client) readLoop() {
	defer close(c.done)
	for {
		_, b, err := c.ws.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			c.err = fmt.Errorf("%w: %v", ErrClosed, err)
			for _, ch := range c.pending {
				close(ch)
			}
			c.pending = nil
			c.mu.Unlock()
			for _, ch := range c.signals {
				close(ch)
			}
			close(c.relays)
			return
		}
		env, m, err := proto.Decode(b)
		if err != nil {
			continue // unknown types from newer servers are ignored
		}
		if env.ID != "" {
			c.mu.Lock()
			ch := c.pending[env.ID]
			delete(c.pending, env.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
				continue
			}
		}
		switch m := m.(type) {
		case *proto.Signal:
			select {
			case c.signals[m.Kind] <- *m: // unknown kinds: nil channel, dropped
			default: // nobody is reading signals; drop rather than stall replies
			}
		case *proto.RelayReady:
			select {
			case c.relays <- *m:
			default:
			}
		}
	}
}

// request sends m and waits for the reply with the same ID.
func (c *Client) request(ctx context.Context, m proto.Message) (proto.Message, error) {
	c.mu.Lock()
	if c.pending == nil {
		err := c.err
		c.mu.Unlock()
		return nil, err
	}
	c.nextID++
	id := strconv.Itoa(c.nextID)
	ch := make(chan proto.Message, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	if err := write(ctx, c.ws, m, id); err != nil {
		return nil, fmt.Errorf("rendezvous: %w", err)
	}
	select {
	case r, ok := <-ch:
		if !ok {
			c.mu.Lock()
			defer c.mu.Unlock()
			return nil, c.err
		}
		if e, ok := r.(*proto.Error); ok {
			return nil, &ServerError{e.Code, e.Message}
		}
		return r, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

func expect[T proto.Message](m proto.Message, err error) (T, error) {
	var zero T
	if err != nil {
		return zero, err
	}
	if t, ok := m.(T); ok {
		return t, nil
	}
	return zero, fmt.Errorf("rendezvous: unexpected reply %s", proto.Type(m))
}

// DeviceID is this device's ID as the server authenticated it.
func (c *Client) DeviceID() string { return c.deviceID }

// STUN is the server's STUN address, or "" if it runs none.
func (c *Client) STUN() string { return c.stun }

// Register publishes where this device can be reached ("transport:host:port")
// and returns the registration as the server stored it.
func (c *Client) Register(ctx context.Context, endpoints []string) (proto.Peer, error) {
	p, err := expect[*proto.Peer](c.request(ctx, proto.Register{Endpoints: endpoints}))
	if err != nil {
		return proto.Peer{}, err
	}
	return *p, nil
}

// Lookup returns a device's registration.
func (c *Client) Lookup(ctx context.Context, deviceID string) (proto.Peer, error) {
	p, err := expect[*proto.Peer](c.request(ctx, proto.Lookup{DeviceID: deviceID}))
	if err != nil {
		return proto.Peer{}, err
	}
	return *p, nil
}

// IssueTicket asks for a ticket others can redeem for this device's
// registration (ttlSeconds 0: the server's default).
func (c *Client) IssueTicket(ctx context.Context, ttlSeconds int) (proto.Ticket, error) {
	t, err := expect[*proto.Ticket](c.request(ctx, proto.TicketIssue{TTLSeconds: ttlSeconds}))
	if err != nil {
		return proto.Ticket{}, err
	}
	return *t, nil
}

// RedeemTicket returns the registration a ticket points to.
func (c *Client) RedeemTicket(ctx context.Context, ticket string) (proto.Peer, error) {
	p, err := expect[*proto.Peer](c.request(ctx, proto.TicketRedeem{Ticket: ticket}))
	if err != nil {
		return proto.Peer{}, err
	}
	return *p, nil
}

// Signal sends a signaling message to device to. It is not acknowledged.
func (c *Client) Signal(ctx context.Context, to, kind string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return write(ctx, c.ws, proto.Signal{To: to, Kind: kind, Data: b}, "")
}

// Signals delivers signaling messages of one kind (proto.Signal*) from
// other devices, so hole punching and WebRTC each read their own; it is
// closed when the connection ends, and nil for unknown kinds. Messages are
// dropped while nobody reads.
func (c *Client) Signals(kind string) <-chan proto.Signal { return c.signals[kind] }

// OpenRelay allocates a relay for a session with peer. Only e2e sessions
// may use a relay; anything else is refused here, before the server sees it.
func (c *Client) OpenRelay(ctx context.Context, session, peer string, mode secure.Mode) (proto.RelayReady, error) {
	if err := mode.CheckPath(true); err != nil {
		return proto.RelayReady{}, err
	}
	r, err := expect[*proto.RelayReady](c.request(ctx, proto.RelayOpen{Session: session, Peer: peer, Mode: string(mode)}))
	if err != nil {
		return proto.RelayReady{}, err
	}
	return *r, nil
}

// Relays delivers relay allocations another device opened with this one.
func (c *Client) Relays() <-chan proto.RelayReady { return c.relays }

// Done is closed when the connection to the server ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close ends the connection.
func (c *Client) Close() error {
	err := c.ws.Close(websocket.StatusNormalClosure, "")
	<-c.done
	return err
}
