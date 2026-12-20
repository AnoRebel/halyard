package rendezvous

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"

	"github.com/coder/websocket"

	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// TransportRelay names relay endpoints; the address is the peer's device ID.
const TransportRelay = "relay"

// RelayTransport carries sessions through the server's ciphertext relay.
// Only e2e sessions may use it: the engine refuses other modes before
// dialing (its dial policy) and the receiver checks again.
type RelayTransport struct {
	Client *Client
}

func (RelayTransport) Name() string   { return TransportRelay }
func (RelayTransport) Relay() bool    { return true }
func (RelayTransport) ByDevice() bool { return true }

// Dial allocates a relay with the device peerID and joins it. The peer joins
// through its listener (Listen).
func (t RelayTransport) Dial(ctx context.Context, peerID string) (net.Conn, error) {
	id := make([]byte, 16)
	rand.Read(id)
	r, err := t.Client.OpenRelay(ctx, base64.RawURLEncoding.EncodeToString(id), peerID, secure.ModeE2E)
	if err != nil {
		return nil, err
	}
	return t.Client.joinRelay(ctx, r)
}

// Listen accepts relays other devices open with this one. addr is ignored.
// Only one listener should use a Client.
func (t RelayTransport) Listen(ctx context.Context, _ string) (net.Listener, error) {
	l := &relayListener{c: t.Client, conns: make(chan net.Conn), done: make(chan struct{})}
	go l.run()
	return l, nil
}

type relayListener struct {
	c     *Client
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *relayListener) run() {
	for {
		select {
		case r, ok := <-l.c.Relays():
			if !ok {
				l.Close()
				return
			}
			go func() {
				c, err := l.c.joinRelay(context.Background(), r)
				if err != nil {
					return
				}
				select {
				case l.conns <- c:
				case <-l.done:
					c.Close()
				}
			}()
		case <-l.done:
			return
		}
	}
}

func (l *relayListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *relayListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *relayListener) Addr() net.Addr { return relayAddr("relay") }

type relayAddr string

func (a relayAddr) Network() string { return TransportRelay }
func (a relayAddr) String() string  { return string(a) }

// JoinRelay connects to an allocated relay. Bytes written go out as binary
// frames of at most proto.MaxRelayFrame bytes.
func JoinRelay(ctx context.Context, r proto.RelayReady) (net.Conn, error) {
	ws, _, err := websocket.Dial(ctx, r.URL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + r.Token}}})
	if err != nil {
		return nil, fmt.Errorf("relay: %w", err)
	}
	ws.SetReadLimit(proto.MaxRelayFrame)
	return relayConn{websocket.NetConn(context.Background(), ws, websocket.MessageBinary)}, nil
}

// joinRelay joins r over a WebSocket, or over HTTP when the control
// connection is HTTP-only or the WebSocket fails.
func (c *Client) joinRelay(ctx context.Context, r proto.RelayReady) (net.Conn, error) {
	var wsErr error
	if !c.httpOnly {
		conn, err := JoinRelay(ctx, r)
		if err == nil {
			return conn, nil
		}
		wsErr = err
	}
	open, err := toHTTP(r.URL, "/v1/http/relay")
	if err != nil {
		return nil, err
	}
	s, err := openHTTPStream(ctx, c.hc, open, http.Header{"Authorization": {"Bearer " + r.Token}})
	if err != nil {
		if wsErr != nil {
			return nil, fmt.Errorf("%w; https: %v", wsErr, err)
		}
		return nil, fmt.Errorf("relay: https: %w", err)
	}
	return &streamConn{s: s}, nil
}

// ErrClosedByServer: the server ended a relay on purpose (a limit, a ban)
// and said why. Reconnecting would meet the same answer.
var ErrClosedByServer = errors.New("closed by the server")

// relayConn splits writes into relay-sized frames, and reports a relay the
// server ended with a reason as ErrClosedByServer.
type relayConn struct{ net.Conn }

func (c relayConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	var ce websocket.CloseError
	if errors.As(err, &ce) && ce.Code == websocket.StatusPolicyViolation {
		err = fmt.Errorf("%w: %s", ErrClosedByServer, ce.Reason)
	}
	return n, err
}

func (c relayConn) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		k := min(len(p), proto.MaxRelayFrame)
		w, err := c.Conn.Write(p[:k])
		n += w
		if err != nil {
			return n, err
		}
		p = p[k:]
	}
	return n, nil
}
