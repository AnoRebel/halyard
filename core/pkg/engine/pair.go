package engine

import (
	"context"
	"net"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/pairing"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// PairOffer creates a one-time short code to show the user.
func (e *Engine) PairOffer(ttl time.Duration) (*pairing.Offer, error) { return pairing.NewOffer(ttl) }

// PairAccept waits on ln for the other device to connect with the code, then
// records it as a peer named name (may be empty).
func (e *Engine) PairAccept(ctx context.Context, ln net.Listener, o *pairing.Offer, name string) (peers.Peer, error) {
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	conn, err := ln.Accept()
	if err != nil {
		if ctx.Err() != nil {
			return peers.Peer{}, ctx.Err()
		}
		return peers.Peer{}, err
	}
	defer conn.Close()
	r, err := pairing.AcceptWithCode(conn, e.id, o)
	if err != nil {
		return peers.Peer{}, err
	}
	return e.savePeer(r, name)
}

// PairJoin connects to addr and pairs using the code shown on the other
// device.
func (e *Engine) PairJoin(ctx context.Context, addr, code, name string) (peers.Peer, error) {
	conn, _, err := e.dial(ctx, addr, secure.ModeE2E)
	if err != nil {
		return peers.Peer{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	r, err := pairing.JoinWithCode(conn, e.id, code)
	if err != nil {
		return peers.Peer{}, err
	}
	return e.savePeer(r, name)
}

func (e *Engine) savePeer(r pairing.Result, name string) (peers.Peer, error) {
	p := peers.Peer{ID: r.PeerID, Name: name, Key: r.PeerKey, PairedAt: time.Now().UTC()}
	return p, e.peers.Put(p)
}
