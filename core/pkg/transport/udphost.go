package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/pion/stun/v3"
	"github.com/quic-go/quic-go"
)

// ErrPunchFailed means no candidate address answered: the NATs between the
// devices do not allow a direct path, so fall back (relay).
var ErrPunchFailed = errors.New("no direct path through the NAT")

// Hole punching: how many opening packets, and how far apart.
const (
	punchPackets  = 5
	punchInterval = 100 * time.Millisecond
)

// UDPHost is one UDP socket shared by QUIC and STUN. A NAT maps per socket,
// so the public address STUN reports is the one QUIC peers can reach after
// punching.
type UDPHost struct {
	qt   *quic.Transport
	stun sync.Mutex // one STUN query at a time (they share the read queue)
}

// NewUDPHost serves QUIC and STUN on pc (e.g. net.ListenUDP). Close closes pc.
func NewUDPHost(pc net.PacketConn) *UDPHost {
	return &UDPHost{qt: &quic.Transport{Conn: pc}}
}

// LocalAddr is the socket's local address.
func (h *UDPHost) LocalAddr() net.Addr { return h.qt.Conn.LocalAddr() }

// Reflexive asks the STUN server at stunAddr (host:port) for this socket's
// public address.
func (h *UDPHost) Reflexive(ctx context.Context, stunAddr string) (netip.AddrPort, error) {
	ua, err := net.ResolveUDPAddr("udp", stunAddr)
	if err != nil {
		return netip.AddrPort{}, err
	}
	req := stun.MustBuild(stun.NewTransactionIDSetter(stun.NewTransactionID()), stun.BindingRequest, stun.Fingerprint)
	h.stun.Lock()
	defer h.stun.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	buf := make([]byte, 1500)
	for attempt := 0; ; attempt++ {
		if _, err := h.qt.WriteTo(req.Raw, ua); err != nil {
			return netip.AddrPort{}, err
		}
		rctx, rcancel := context.WithTimeout(ctx, 500*time.Millisecond) // UDP loss: resend
		for {
			n, _, err := h.qt.ReadNonQUICPacket(rctx, buf)
			if err != nil {
				break
			}
			var res stun.Message
			if !stun.IsMessage(buf[:n]) || res.UnmarshalBinary(buf[:n]) != nil ||
				res.TransactionID != req.TransactionID || res.Type != stun.BindingSuccess {
				continue // punch packets and stray traffic share this queue
			}
			var xa stun.XORMappedAddress
			if err := xa.GetFrom(&res); err != nil {
				rcancel()
				return netip.AddrPort{}, fmt.Errorf("stun: %w", err)
			}
			rcancel()
			ip, _ := netip.AddrFromSlice(xa.IP)
			return netip.AddrPortFrom(ip.Unmap(), uint16(xa.Port)), nil
		}
		rcancel()
		if ctx.Err() != nil {
			return netip.AddrPort{}, fmt.Errorf("stun %s: no answer", stunAddr)
		}
	}
}

// Punch sends a few one-byte packets (not QUIC: the fixed bit is unset, so
// the peer's QUIC stack ignores them) to each address, opening this side's
// NAT for packets from them. It returns at once.
func (h *UDPHost) Punch(addrs []netip.AddrPort) {
	go func() {
		for i := 0; i < punchPackets; i++ {
			for _, a := range addrs {
				h.qt.WriteTo([]byte{0}, net.UDPAddrFromAddrPort(a))
			}
			time.Sleep(punchInterval)
		}
	}()
}

// Listen accepts QUIC sessions (and probes) on the socket.
func (h *UDPHost) Listen() (net.Listener, error) {
	tlsConf, err := serverTLS()
	if err != nil {
		return nil, err
	}
	ln, err := h.qt.Listen(tlsConf, quicConfig())
	if err != nil {
		return nil, err
	}
	return newQUICListener(ln), nil
}

// DialAny dials every address at once from the socket and keeps the first
// QUIC session that connects. QUIC retransmits its first packets, which
// punch this side's NAT while the peer punches its own. It fails with
// ErrPunchFailed when none connects before ctx ends.
func (h *UDPHost) DialAny(ctx context.Context, addrs []netip.AddrPort) (net.Conn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		c   net.Conn
		err error
	}
	res := make(chan result, len(addrs))
	for _, a := range addrs {
		go func() {
			conn, err := h.qt.Dial(ctx, net.UDPAddrFromAddrPort(a), clientTLS(), quicConfig())
			if err != nil {
				res <- result{nil, err}
				return
			}
			c, err := openStream(ctx, conn, streamHeader)
			res <- result{c, err}
		}()
	}
	var won net.Conn
	for range addrs {
		r := <-res
		if r.err == nil && won == nil {
			won = r.c
			cancel() // stop the other attempts
		} else if r.err == nil {
			r.c.(*streamConn).conn.CloseWithError(0, "")
		}
	}
	if won == nil {
		return nil, fmt.Errorf("%w (tried %d addresses)", ErrPunchFailed, len(addrs))
	}
	return won, nil
}

// Close closes every connection on the socket and the socket (quic-go
// leaves a socket it did not create open).
func (h *UDPHost) Close() error {
	err := h.qt.Close()
	if cerr := h.qt.Conn.Close(); err == nil {
		err = cerr
	}
	return err
}
