// Package transport connects peers. This change ships only the loopback
// transport (local demos and tests); later changes add LAN, overlay, QUIC
// and relay transports behind the same two functions.
package transport

import (
	"context"
	"fmt"
	"net"
)

// Transport dials and listens for peer connections.
type Transport interface {
	Name() string
	Listen(ctx context.Context, addr string) (net.Listener, error)
	Dial(ctx context.Context, addr string) (net.Conn, error)
	// Relay reports whether connections pass through a relay (e2e only).
	Relay() bool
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
