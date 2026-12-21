// Package transport connects peers. A Transport turns an address into a
// reliable, ordered byte stream (net.Conn) in both directions; everything
// above it (handshake, session protocol, resume) is the same on every
// transport. A Registry holds the transports in preference order and dials
// a peer's endpoints in that order.
package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// Transport dials and listens for peer connections.
//
// Conns are plain net.Conn: one reliable byte stream per session. Stream
// transports (QUIC) expose one stream per Conn; Close ends that stream.
type Transport interface {
	// Name identifies the transport in endpoints and in a session's path
	// ("loopback", "lan", "tailscale", "netbird", "quic", "relay", ...).
	Name() string
	Listen(ctx context.Context, addr string) (net.Listener, error)
	Dial(ctx context.Context, addr string) (net.Conn, error)
	// Relay reports whether connections pass through a relay. Only e2e
	// sessions may use such a transport.
	Relay() bool
}

// ByDevice is implemented by transports addressed by the peer's device ID
// instead of a network address (hole punching and relay through the
// rendezvous server); the engine tries them for every peer.
type ByDevice interface{ ByDevice() bool }

// Endpoint is one way to reach a peer: a transport name and an address in
// that transport's format.
type Endpoint struct {
	Transport string `json:"transport"`
	Addr      string `json:"addr"`
}

func (e Endpoint) String() string { return e.Transport + ":" + e.Addr }

// ParseEndpoint reads "transport:addr". Without a known transport prefix the
// whole string is an address for def ("127.0.0.1:47474" stays an address).
func ParseEndpoint(s, def string, known func(string) bool) Endpoint {
	if name, addr, ok := strings.Cut(s, ":"); ok && known(name) {
		return Endpoint{Transport: name, Addr: addr}
	}
	return Endpoint{Transport: def, Addr: s}
}

// Attempt records one dial attempt.
type Attempt struct {
	Endpoint Endpoint `json:"endpoint"`
	Error    string   `json:"error,omitempty"`
}

// ErrNoPath is returned when no endpoint could be dialed.
var ErrNoPath = errors.New("no transport path reached the peer")

type entry struct {
	t       Transport
	timeout time.Duration
}

// Registry holds transports in preference order. Transports may be added
// while it is in use (a rendezvous server connected at runtime).
type Registry struct {
	mu   sync.RWMutex
	list []entry
}

func (r *Registry) entries() []entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.list[:len(r.list):len(r.list)]
}

// Add appends t (lower preference than those added before); each dial
// attempt on it is bounded by timeout (0 means only ctx bounds it).
func (r *Registry) Add(t Transport, timeout time.Duration) {
	r.mu.Lock()
	r.list = append(r.list, entry{t, timeout})
	r.mu.Unlock()
}

// Get returns the transport named name.
func (r *Registry) Get(name string) (Transport, bool) {
	for _, e := range r.entries() {
		if e.t.Name() == name {
			return e.t, true
		}
	}
	return nil, false
}

// Has reports whether a transport is named name.
func (r *Registry) Has(name string) bool { _, ok := r.Get(name); return ok }

// Transports lists the transports in preference order.
func (r *Registry) Transports() []Transport {
	list := r.entries()
	out := make([]Transport, len(list))
	for i, e := range list {
		out[i] = e.t
	}
	return out
}

// Dial tries eps in transport preference order (endpoints of one transport
// keep their given order) and returns the first connection, the transport
// that made it, and every attempt so far. Endpoints of unregistered
// transports are skipped and recorded. When allow is non-nil, transports
// it rejects are skipped with its error (e.g. relays for non-e2e sessions).
func (r *Registry) Dial(ctx context.Context, eps []Endpoint, allow func(Transport) error) (net.Conn, Transport, []Attempt, error) {
	var attempts []Attempt
	for _, ep := range eps {
		if !r.Has(ep.Transport) {
			attempts = append(attempts, Attempt{ep, "unknown transport"})
		}
	}
	for _, e := range r.entries() {
		for _, ep := range eps {
			if ep.Transport != e.t.Name() {
				continue
			}
			if allow != nil {
				if err := allow(e.t); err != nil {
					attempts = append(attempts, Attempt{ep, err.Error()})
					continue
				}
			}
			dctx, cancel := ctx, context.CancelFunc(func() {})
			if e.timeout > 0 {
				dctx, cancel = context.WithTimeout(ctx, e.timeout)
			}
			c, err := e.t.Dial(dctx, ep.Addr)
			cancel()
			if err == nil {
				return c, e.t, append(attempts, Attempt{Endpoint: ep}), nil
			}
			attempts = append(attempts, Attempt{ep, err.Error()})
			if ctx.Err() != nil {
				return nil, nil, attempts, ctx.Err()
			}
		}
	}
	return nil, nil, attempts, fmt.Errorf("%w (%d attempts)", ErrNoPath, len(attempts))
}

// Loopback is TCP restricted to loopback addresses.
type Loopback struct{}

func (Loopback) Name() string { return "loopback" }
func (Loopback) Relay() bool  { return false }

func (Loopback) Listen(ctx context.Context, addr string) (net.Listener, error) {
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	if err := checkLoopback(addr); err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	return lc.Listen(ctx, "tcp", addr)
}

func (Loopback) Dial(ctx context.Context, addr string) (net.Conn, error) {
	if err := checkLoopback(addr); err != nil {
		return nil, err
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

func checkLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("loopback transport: %s is not a loopback address (network transports arrive in a later release)", addr)
	}
	return nil
}
