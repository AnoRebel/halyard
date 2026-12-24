package discovery

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/transport"
	"github.com/enbility/zeroconf/v3"
	"github.com/enbility/zeroconf/v3/api"
)

// Service is the DNS-SD service type. QUIC runs over UDP, and DNS-SD uses
// "_udp" for every protocol other than TCP (RFC 6763 §7).
const Service = "_halyard._udp"

// ProtocolVersion is advertised in the TXT record ("v=").
const ProtocolVersion = 1

// TransportLAN names the endpoints LAN discovery produces.
const TransportLAN = "lan"

// LAN announces this device and browses for others with mDNS. The zero
// value is ready to use.
type LAN struct {
	mu    sync.Mutex
	peers map[string]Peer
	self  string

	// Set where the mDNS library can't look these up itself (platform), and
	// by tests: an in-memory network instead of real multicast.
	conns  api.ConnectionFactory
	ifaces api.InterfaceProvider
	ips    []string
	addrs  func() []string // when set, the announcement follows these
}

// Announcement is what this device advertises.
type Announcement struct {
	DeviceID string
	Port     int // where the LAN transport listens
	Caps     []string
}

func (a Announcement) txt() []string {
	txt := []string{"id=" + a.DeviceID, "v=" + strconv.Itoa(ProtocolVersion)}
	if len(a.Caps) > 0 {
		txt = append(txt, "caps="+strings.Join(a.Caps, ","))
	}
	return txt
}

// Announce advertises a until stop is called. The host name is derived from
// the device ID, so the machine's own name is never published.
func (l *LAN) Announce(a Announcement) (stop func(), err error) {
	if a.DeviceID == "" || a.Port <= 0 {
		return nil, fmt.Errorf("discovery: announce needs a device ID and port")
	}
	l.mu.Lock()
	l.self = a.DeviceID
	l.platform()
	l.mu.Unlock()
	if l.addrs != nil {
		return followAddrs(l.addrs, addrPoll, func(ips []string) (func(), error) { return l.register(a, ips) }), nil
	}
	return l.register(a, l.ips)
}

func (l *LAN) register(a Announcement, ips []string) (stop func(), err error) {
	var opts []zeroconf.ServerOption
	var ifs []net.Interface
	if l.conns != nil {
		opts = append(opts, zeroconf.WithServerConnFactory(l.conns), zeroconf.WithServerInterfaceProvider(l.ifaces))
		ifs = l.ifaces.MulticastInterfaces()
	}
	s, err := zeroconf.RegisterProxy(a.DeviceID, Service, "local.", a.Port, "halyard-"+a.DeviceID, ips, a.txt(), ifs, opts...)
	if err != nil {
		return nil, fmt.Errorf("discovery: mDNS announce: %w", err)
	}
	return s.Shutdown, nil
}

// Browse watches the LAN until ctx ends, keeping Peers up to date. It fails
// at once when no multicast-capable interface is usable.
func (l *LAN) Browse(ctx context.Context) error {
	var entries, removed chan *zeroconf.ServiceEntry = make(chan *zeroconf.ServiceEntry), make(chan *zeroconf.ServiceEntry)
	var opts []zeroconf.ClientOption
	l.mu.Lock()
	l.platform()
	l.mu.Unlock()
	if l.conns != nil {
		opts = append(opts, zeroconf.WithClientConnFactory(l.conns), zeroconf.WithClientInterfaceProvider(l.ifaces))
	}
	done := make(chan error, 1)
	go func() { done <- zeroconf.Browse(ctx, Service, "local.", entries, removed, opts...) }()
	for {
		select {
		// The library closes both channels when browsing ends.
		case e, ok := <-entries:
			if !ok {
				entries = nil
				continue
			}
			l.add(e)
		case e, ok := <-removed:
			if !ok {
				removed = nil
				continue
			}
			l.mu.Lock()
			delete(l.peers, txtValue(e.Text, "id"))
			l.mu.Unlock()
		case err := <-done:
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				return fmt.Errorf("discovery: mDNS browse: %w", err)
			}
			return nil
		}
	}
}

func (l *LAN) add(e *zeroconf.ServiceEntry) {
	id := txtValue(e.Text, "id")
	if id == "" || e.Port <= 0 {
		return
	}
	var eps []transport.Endpoint
	for _, ip := range slices.Concat(e.AddrIPv4, e.AddrIPv6) {
		// mDNS answers carry no interface, and a link-local IPv6 address
		// cannot be dialed without one.
		if ip.To4() == nil && ip.IsLinkLocalUnicast() {
			continue
		}
		eps = append(eps, transport.Endpoint{Transport: TransportLAN, Addr: net.JoinHostPort(ip.String(), strconv.Itoa(e.Port))})
	}
	if len(eps) == 0 {
		return
	}
	var caps []string
	if c := txtValue(e.Text, "caps"); c != "" {
		caps = strings.Split(c, ",")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if id == l.self {
		return
	}
	if l.peers == nil {
		l.peers = map[string]Peer{}
	}
	// Expiry is not read: the library updates it after sending the entry
	// (a data race), and it reports expired entries on the removed channel.
	l.peers[id] = Peer{ID: id, Source: SourceLAN, Endpoints: eps, Caps: caps, Seen: time.Now()}
}

// Peers returns the devices currently seen on the LAN, sorted by ID.
func (l *LAN) Peers() []Peer {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Peer, 0, len(l.peers))
	for _, p := range l.peers {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Peer) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func txtValue(txt []string, key string) string {
	for _, kv := range txt {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}
