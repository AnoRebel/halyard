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
// WebRTC ("webrtc") and relay ("relay") transports after the direct ones.
// It may be called while the engine runs (ServerReady tells receivers),
// but only once: an engine keeps its server until Close.
func (e *Engine) UseRendezvous(ctx context.Context, url, token string) error {
	if u := e.ServerURL(); u != "" {
		return &ServerSetError{URL: u}
	}
	c, err := rendezvous.DialWith(ctx, url, e.id, token, rendezvous.Options{Anonymous: e.cfg.Anonymous})
	if err != nil {
		return err
	}
	pc, err := net.ListenPacket("udp", ":0") // any port: STUN tells peers which
	if err != nil {
		c.Close()
		return err
	}
	h := transport.NewUDPHost(pc)
	e.mu.Lock()
	if e.rdv != nil { // another call won
		u := e.rdvURL
		e.mu.Unlock()
		h.Close()
		c.Close()
		return &ServerSetError{URL: u}
	}
	e.reg.Add(rendezvous.NewPunch(c, h), PunchTimeout)
	e.reg.Add(rendezvous.NewWebRTC(c), DialTimeout) // explicit webrtc:ID only (browser peers)
	e.reg.Add(rendezvous.RelayTransport{Client: c}, DialTimeout)
	e.closers = append(e.closers, h.Close, c.Close)
	e.rdv, e.rdvURL, e.rdvToken = c, url, token
	close(e.rdvUp)
	e.mu.Unlock()
	return nil
}

// ServerSetError: the engine already uses a rendezvous server.
type ServerSetError struct{ URL string }

func (s *ServerSetError) Error() string {
	return "already using the server " + s.URL + " (restart to use another)"
}

// ServerURL is the rendezvous server in use ("" for none).
func (e *Engine) ServerURL() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rdvURL
}

// ServerReady is closed once the engine uses a rendezvous server.
func (e *Engine) ServerReady() <-chan struct{} { return e.rdvUp }

func (e *Engine) rendezvous() *rendezvous.Client {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rdv
}
