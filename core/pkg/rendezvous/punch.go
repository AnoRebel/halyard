package rendezvous

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// TransportPunch names hole-punched QUIC endpoints; the address is the
// peer's device ID.
const TransportPunch = "quic"

// PunchTransport connects devices behind NATs directly: the dialer sends its
// public address (from the server's STUN) in a punch signal; the peer
// punches toward it and answers with its own; the dialer then dials it.
// It is the only reader of the client's punch signals.
type PunchTransport struct {
	Client *Client
	Host   *transport.UDPHost

	once    sync.Once
	mu      sync.Mutex
	waiting map[string]waiter // by punch session ID
}

type waiter struct {
	peer  string
	reply chan proto.PunchData
}

// NewPunch serves hole punching on h, coordinated through c.
func NewPunch(c *Client, h *transport.UDPHost) *PunchTransport {
	return &PunchTransport{Client: c, Host: h, waiting: map[string]waiter{}}
}

func (p *PunchTransport) Name() string   { return TransportPunch }
func (p *PunchTransport) Relay() bool    { return false }
func (p *PunchTransport) ByDevice() bool { return true }
func (p *PunchTransport) start()         { p.once.Do(func() { go p.route() }) }

// Listen accepts punched connections. addr is ignored: the socket is Host's.
func (p *PunchTransport) Listen(ctx context.Context, _ string) (net.Listener, error) {
	p.start()
	return p.Host.Listen()
}

// route hands answers to waiting dialers and answers new requests.
func (p *PunchTransport) route() {
	for s := range p.Client.Signals(proto.SignalPunch) {
		var d proto.PunchData
		if json.Unmarshal(s.Data, &d) != nil {
			continue
		}
		p.mu.Lock()
		w, ok := p.waiting[d.Session]
		p.mu.Unlock()
		if ok {
			if w.peer == s.From { // the server stamps From; others cannot answer for the peer
				select {
				case w.reply <- d:
				default:
				}
			}
			continue
		}
		go p.answer(s.From, d)
	}
}

// answer punches toward a dialer and tells it where to dial. Anyone on the
// server can ask, but it only costs a few 1-byte packets; the session
// handshake decides who may transfer.
func (p *PunchTransport) answer(from string, d proto.PunchData) {
	addrs := parseAddrs(d.Addrs)
	if len(addrs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	own, err := p.reflexive(ctx)
	if err != nil {
		return
	}
	p.Host.Punch(addrs)
	p.Client.Signal(ctx, from, proto.SignalPunch, proto.PunchData{Session: d.Session, Addrs: []string{own.String()}, At: time.Now().UTC()})
}

func (p *PunchTransport) reflexive(ctx context.Context) (netip.AddrPort, error) {
	if p.Client.STUN() == "" {
		return netip.AddrPort{}, errors.New("the rendezvous server offers no STUN")
	}
	return p.Host.Reflexive(ctx, p.Client.STUN())
}

// Dial punches through to the device peerID; it fails with
// transport.ErrPunchFailed when the peer does not answer or no direct path
// opens before ctx ends.
func (p *PunchTransport) Dial(ctx context.Context, peerID string) (net.Conn, error) {
	p.start()
	own, err := p.reflexive(ctx)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 12)
	rand.Read(b)
	sid := base64.RawURLEncoding.EncodeToString(b)
	w := waiter{peer: peerID, reply: make(chan proto.PunchData, 1)}
	p.mu.Lock()
	p.waiting[sid] = w
	p.mu.Unlock()
	defer func() { p.mu.Lock(); delete(p.waiting, sid); p.mu.Unlock() }()

	if err := p.Client.Signal(ctx, peerID, proto.SignalPunch, proto.PunchData{Session: sid, Addrs: []string{own.String()}, At: time.Now().UTC()}); err != nil {
		return nil, err
	}
	select {
	case d := <-w.reply:
		addrs := parseAddrs(d.Addrs)
		if len(addrs) == 0 {
			return nil, fmt.Errorf("%w: the peer sent no addresses", transport.ErrPunchFailed)
		}
		return p.Host.DialAny(ctx, addrs)
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: the peer did not answer", transport.ErrPunchFailed)
	}
}

func parseAddrs(ss []string) []netip.AddrPort {
	var out []netip.AddrPort
	for _, s := range ss {
		if a, err := netip.ParseAddrPort(s); err == nil {
			out = append(out, a)
		}
	}
	return out
}
