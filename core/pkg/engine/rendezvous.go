package engine

import (
	"context"
	"net"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// PunchTimeout bounds a hole-punch attempt before the relay is tried.
const PunchTimeout = 5 * time.Second

// UseRendezvous connects to the rendezvous server at url (wss://host/v1/ws,
// or https://host for HTTP-only mode)
// with the optional instance token, and adds hole-punched QUIC ("quic"),
// WebRTC ("webrtc") and relay ("relay") transports after the direct ones. Call it once, before
// sending or receiving; Close disconnects.
func (e *Engine) UseRendezvous(ctx context.Context, url, token string) error {
	c, err := rendezvous.Dial(ctx, url, e.id, token)
	if err != nil {
		return err
	}
	pc, err := net.ListenPacket("udp", ":0") // any port: STUN tells peers which
	if err != nil {
		c.Close()
		return err
	}
	h := transport.NewUDPHost(pc)
	e.reg.Add(rendezvous.NewPunch(c, h), PunchTimeout)
	e.reg.Add(rendezvous.NewWebRTC(c), DialTimeout) // explicit webrtc:ID only (browser peers)
	e.reg.Add(rendezvous.RelayTransport{Client: c}, DialTimeout)
	e.closers = append(e.closers, h.Close, c.Close)
	e.rdv = c
	return nil
}
