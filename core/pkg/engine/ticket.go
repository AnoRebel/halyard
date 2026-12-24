package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/pairing"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/wlynxg/anet"
)

// IssuedTicket is a pairing ticket this device handed out. Done delivers
// the device that used it; it is closed unused when the ticket expires.
type IssuedTicket struct {
	Ticket  string            `json:"ticket"`
	Link    string            `json:"link"`
	Expires time.Time         `json:"expires"`
	Done    <-chan peers.Peer `json:"-"`
}

type issued struct {
	offer *pairing.TicketOffer
	name  string
	done  chan peers.Peer
}

// IssueTicket creates a one-time pairing ticket naming this device's
// addresses at port (the port it receives on). The device that uses it is
// saved as name (may be empty). Tickets are answered by Receive on any
// listener at that port.
func (e *Engine) IssueTicket(port int, name string, ttl time.Duration) (*IssuedTicket, error) {
	hints := localHints(port)
	if len(hints) == 0 {
		return nil, errors.New("this device has no network address to put in a ticket")
	}
	o, err := pairing.NewTicket(e.id, hints, ttl)
	if err != nil {
		return nil, err
	}
	it := &issued{offer: o, name: name, done: make(chan peers.Peer, 1)}
	tok := string(o.Ticket.Token)
	e.mu.Lock()
	e.tickets[tok] = it
	e.mu.Unlock()
	time.AfterFunc(ttl, func() { // unused: forget it
		e.mu.Lock()
		if e.tickets[tok] == it {
			delete(e.tickets, tok)
			close(it.done)
		}
		e.mu.Unlock()
	})
	return &IssuedTicket{Ticket: o.Ticket.Encode(), Link: o.Ticket.Link(), Expires: time.Unix(o.Ticket.Expires, 0), Done: it.done}, nil
}

// PairTicket pairs with the device that issued ticket (its text or its
// halyard://pair link), dialing the addresses it names, and saves it as
// name (may be empty) with the address that answered.
func (e *Engine) PairTicket(ctx context.Context, ticket, name string) (peers.Peer, error) {
	t, err := pairing.ParseTicket(ticket)
	if err != nil {
		return peers.Peer{}, err
	}
	if time.Now().Unix() > t.Expires {
		return peers.Peer{}, pairing.ErrExpired
	}
	conn, _, attempts, err := e.dialAny(ctx, t.Hints, secure.ModeE2E)
	if err != nil {
		return peers.Peer{}, fmt.Errorf("could not reach the device at any address in the ticket: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	r, err := pairing.JoinWithTicket(conn, e.id, t)
	if err != nil {
		return peers.Peer{}, err
	}
	p := peers.Peer{ID: r.PeerID, Name: name, Key: r.PeerKey, PairedAt: time.Now().UTC(), Addrs: []string{attempts[len(attempts)-1].Endpoint.String()}}
	return p, e.peers.Put(p)
}

func (e *Engine) hasTickets() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.tickets) > 0
}

// ticketJoin reports whether conn starts with a ticket join (a JSON line
// carrying a token, see pairing.JoinWithTicket), and returns the connection
// to use from then on.
func ticketJoin(conn net.Conn) (token []byte, c net.Conn) {
	pc := &peekConn{Conn: conn, r: bufio.NewReaderSize(conn, 4096)}
	conn.SetReadDeadline(time.Now().Add(handshakeTimeout))
	defer conn.SetReadDeadline(time.Time{})
	if b, err := pc.r.Peek(1); err != nil || b[0] != '{' {
		return nil, pc
	}
	for n := 2; n <= 4096; n++ {
		b, err := pc.r.Peek(n)
		if err != nil {
			return nil, pc
		}
		if b[n-1] == '\n' {
			var m struct{ Token []byte }
			if json.Unmarshal(b, &m) != nil {
				return nil, pc
			}
			return m.Token, pc
		}
	}
	return nil, pc
}

// answerTicket runs the issuer's side of a ticket join on conn.
func (e *Engine) answerTicket(conn net.Conn, token []byte) {
	e.mu.Lock()
	it := e.tickets[string(token)]
	e.mu.Unlock()
	if it == nil {
		return // unknown or expired: the joiner times out
	}
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	r, err := pairing.AcceptTicket(conn, e.id, it.offer)
	if err != nil {
		return
	}
	e.mu.Lock()
	owned := e.tickets[string(token)] == it
	delete(e.tickets, string(token))
	e.mu.Unlock()
	p, err := e.savePeer(r, it.name)
	if err != nil || !owned {
		return
	}
	it.done <- p
	close(it.done)
	e.raw.Emit(events.Event{Kind: events.Paired, Peer: p.ID})
}

// localHints are this device's addresses at port, for a ticket: every up,
// non-loopback interface address except container and VM bridges.
func localHints(port int) []string {
	ifs, _ := anet.Interfaces() // net's own fails on Android
	var out []string
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || bridge(ifc.Name) {
			continue
		}
		addrs, _ := anet.InterfaceAddrsByInterface(&ifc)
		for _, a := range addrs {
			ip, ok := a.(*net.IPNet)
			if !ok || ip.IP.IsLinkLocalUnicast() || ip.IP.IsLoopback() {
				continue
			}
			out = append(out, "lan:"+net.JoinHostPort(ip.IP.String(), fmt.Sprint(port)))
		}
	}
	// IPv4 first: more likely to be reachable.
	slices.SortStableFunc(out, func(a, b string) int { return strings.Count(a, ":") - strings.Count(b, ":") })
	return out
}

func bridge(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "podman", "cni"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
