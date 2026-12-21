package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/pairing"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// One-shot codes let two parties that never paired (a browser and a device,
// or two devices over the internet) trust each other for one transfer. The
// waiting side reserves a slot on the server and shows SLOT-NNNN-NNNN; the
// slot locates it, the last 8 digits are the SPAKE2 password of the code
// exchange (core/pkg/pairing), so the server never learns them. The
// exchange runs on its own connection; afterwards each side trusts the
// other's key in memory only, and the session runs as with a paired device.

// ErrCodeNeedsServer: codes are located through a rendezvous server.
var ErrCodeNeedsServer = errors.New("codes need a server: use --server (or HALYARD_SERVER)")

// CodeTTL is how long a code can be used.
const CodeTTL = 10 * time.Minute

// Code is a one-shot code this device waits on.
type Code struct {
	Code    string // SLOT-NNNN-NNNN, to show to the other side
	Expires time.Time
	offer   *pairing.Offer
	done    chan codeResult // the first exchange, right or wrong
}

type codeResult struct {
	peer peers.Peer
	err  error
}

// NewCode reserves a code slot on the server.
func (e *Engine) NewCode(ctx context.Context) (*Code, error) {
	if e.rendezvous() == nil {
		return nil, ErrCodeNeedsServer
	}
	t, err := e.rendezvous().IssueCode(ctx)
	if err != nil {
		return nil, err
	}
	o, err := pairing.NewOffer(CodeTTL)
	if err != nil {
		return nil, err
	}
	return &Code{Code: t.Ticket + "-" + o.Code, Expires: t.Expires, offer: o, done: make(chan codeResult, 1)}, nil
}

// Wait returns the peer the code was used by, or why the exchange failed (a
// wrong code burns it).
func (c *Code) Wait(ctx context.Context) (peers.Peer, error) {
	select {
	case r := <-c.done:
		return r.peer, r.err
	case <-ctx.Done():
		return peers.Peer{}, ctx.Err()
	case <-time.After(time.Until(c.Expires)):
		return peers.Peer{}, pairing.ErrExpired
	}
}

// ParseCode splits a code into its slot and its secret (the last 8 digits).
func ParseCode(code string) (slot, secret string, err error) {
	d := pairing.NormalizeCode(code)
	if len(d) < 9 || len(d) > 12 {
		return "", "", fmt.Errorf("%q is not a code (it looks like 17-4821-7703)", code)
	}
	n, _ := strconv.Atoi(d[:len(d)-8])
	return strconv.Itoa(n), d[len(d)-8:], nil
}

// JoinCode runs the code exchange with the device that shows code and
// trusts it for this process; the result names the peer for Send.
func (e *Engine) JoinCode(ctx context.Context, code string) (peers.Peer, error) {
	slot, secret, err := ParseCode(code)
	if err != nil {
		return peers.Peer{}, err
	}
	if e.rendezvous() == nil {
		return peers.Peer{}, ErrCodeNeedsServer
	}
	p, err := e.rendezvous().RedeemTicket(ctx, slot)
	var se *rendezvous.ServerError
	if errors.As(err, &se) && se.Code == proto.CodeNotFound {
		return peers.Peer{}, errors.New("code not found or expired (ask for a new one)")
	}
	if err != nil {
		return peers.Peer{}, err
	}
	names := p.Transports
	if len(names) == 0 { // a device: the core's own device-addressed transports
		names = []string{rendezvous.TransportPunch, rendezvous.TransportRelay}
	}
	var addrs []string
	for _, n := range names {
		addrs = append(addrs, n+":"+p.DeviceID)
	}
	// The exchange is its own end-to-end protocol, so a relay may carry it.
	conn, tr, attempts, err := e.dialAny(ctx, addrs, secure.ModeE2E)
	if err != nil {
		return peers.Peer{}, fmt.Errorf("cannot reach the device with that code (%s): %w", attemptErrors(attempts), err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	r, err := pairing.JoinWithCode(conn, e.id, secret)
	if err != nil {
		return peers.Peer{}, codeErr(err)
	}
	return e.trust(r, tr), nil
}

// trust keeps the peer of a code exchange for this process, reachable on
// the transport the exchange used (a browser takes only WebRTC).
func (e *Engine) trust(r pairing.Result, tr transport.Transport) peers.Peer {
	p := peers.Peer{ID: r.PeerID, Key: r.PeerKey, PairedAt: time.Now()}
	switch tr.Name() {
	case rendezvous.TransportPunch, rendezvous.TransportRelay, rendezvous.TransportWebRTC:
		p.Addrs = []string{tr.Name() + ":" + r.PeerID}
	}
	e.peers.Trust(p)
	return p
}

func codeErr(err error) error {
	if errors.Is(err, pairing.ErrWrongCode) {
		return errors.New("wrong code (it can't be used again: ask for a new one)")
	}
	return err
}

// answerCode runs the code exchange on an incoming connection.
func (e *Engine) answerCode(conn net.Conn, tr transport.Transport, c *Code) {
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	r, err := pairing.AcceptWithCode(conn, e.id, c.offer)
	res := codeResult{err: codeErr(err)}
	if err == nil {
		res.peer = e.trust(r, tr)
	}
	if errors.Is(err, pairing.ErrUsed) {
		return // a later attempt on a burnt code: the first result stands
	}
	select {
	case c.done <- res:
	default:
	}
}

// isCode reports whether conn starts with a code exchange (a JSON line)
// rather than a session handshake (a 4-byte length, first byte 0), and
// returns the connection to use from then on.
func isCode(conn net.Conn) (bool, net.Conn) {
	pc := &peekConn{Conn: conn, r: bufio.NewReader(conn)}
	conn.SetReadDeadline(time.Now().Add(handshakeTimeout))
	b, err := pc.r.Peek(1)
	conn.SetReadDeadline(time.Time{})
	return err == nil && b[0] == '{', pc
}

// AwaitCode accepts connections on lns until one runs the exchange for c,
// and returns the peer that used the code. Other connections are dropped.
func (e *Engine) AwaitCode(ctx context.Context, lns []net.Listener, c *Code) (peers.Peer, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for _, ln := range lns {
		tr := e.reg.Transports()[0]
		if l, ok := ln.(*Listener); ok {
			tr = l.Transport
		}
		go func() {
			defer ln.Close()
			stop := context.AfterFunc(ctx, func() { ln.Close() })
			defer stop()
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					defer conn.Close()
					if ok, pc := isCode(conn); ok {
						e.answerCode(pc, tr, c)
					}
				}()
			}
		}()
	}
	return c.Wait(ctx)
}

// peekConn reads through a buffer (to look at the first byte) and keeps the
// channel binding of the connection it wraps.
type peekConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *peekConn) ChannelBinding() ([]byte, error) {
	if b, ok := c.Conn.(secure.ChannelBinder); ok {
		return b.ChannelBinding()
	}
	return nil, nil
}
