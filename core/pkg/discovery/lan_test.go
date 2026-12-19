package discovery

import (
	"context"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/enbility/zeroconf/v3/api"
)

// bus is an in-memory multicast network: a packet to a multicast address
// reaches every other conn, a packet to a conn's address reaches only it.
type bus struct {
	mu    sync.Mutex
	conns []*busConn
	next  int
}

type busConn struct {
	b      *bus
	addr   *net.UDPAddr
	in     chan []byte
	closed chan struct{}
	once   sync.Once
}

func (b *bus) conn() *busConn {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	c := &busConn{b: b, addr: &net.UDPAddr{IP: net.IPv4(10, 0, 0, byte(b.next)), Port: 5353},
		in: make(chan []byte, 256), closed: make(chan struct{})}
	b.conns = append(b.conns, c)
	return c
}

func (b *bus) CreateIPv4Conn([]net.Interface) (api.PacketConn, error) { return b.conn(), nil }
func (b *bus) CreateIPv6Conn([]net.Interface) (api.PacketConn, error) { return b.conn(), nil }
func (b *bus) MulticastInterfaces() []net.Interface {
	return []net.Interface{{Index: 1, MTU: 1500, Name: "bus0", Flags: net.FlagUp | net.FlagMulticast}}
}

func (c *busConn) ReadFrom(p []byte) (int, int, net.Addr, error) {
	select {
	case m := <-c.in:
		return copy(p, m[1:]), 1, &net.UDPAddr{IP: net.IPv4(10, 0, 0, m[0]), Port: 5353}, nil
	case <-c.closed:
		return 0, 0, nil, net.ErrClosed
	}
}

func (c *busConn) WriteTo(p []byte, _ int, dst net.Addr) (int, error) {
	msg := append([]byte{c.addr.IP.To4()[3]}, p...)
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	for _, o := range c.b.conns {
		if o == c || (dst.String() != o.addr.String() && !dst.(*net.UDPAddr).IP.IsMulticast()) {
			continue
		}
		select {
		case o.in <- msg:
		default:
		}
	}
	return len(p), nil
}

func (c *busConn) Close() error                               { c.once.Do(func() { close(c.closed) }); return nil }
func (c *busConn) JoinGroup(*net.Interface, net.Addr) error   { return nil }
func (c *busConn) LeaveGroup(*net.Interface, net.Addr) error  { return nil }
func (c *busConn) SetMulticastTTL(int) error                  { return nil }
func (c *busConn) SetMulticastHopLimit(int) error             { return nil }
func (c *busConn) SetMulticastInterface(*net.Interface) error { return nil }

func onBus(b *bus, ip string) *LAN { return &LAN{conns: b, ifaces: b, ips: []string{ip}} }

func waitFor(t *testing.T, l *LAN, ok func([]Peer) bool) []Peer {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p := l.Peers(); ok(p) {
			return p
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out; peers: %+v", l.Peers())
	return nil
}

// Two announcers on an in-memory network (no real interfaces, no egress)
// find each other, never list themselves, and a departed peer disappears.
func TestLANDiscovery(t *testing.T) {
	b := &bus{}
	alice, bob := onBus(b, "192.168.7.10"), onBus(b, "192.168.7.20")
	bob.ips = append(bob.ips, "fe80::1") // link-local: not dialable, dropped
	stopA, err := alice.Announce(Announcement{DeviceID: "aliceid", Port: 47474, Caps: []string{"quic", "zstd"}})
	if err != nil {
		t.Fatal(err)
	}
	defer stopA()
	stopB, err := bob.Announce(Announcement{DeviceID: "bobid", Port: 47480})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, l := range []*LAN{alice, bob} {
		go func() {
			if err := l.Browse(ctx); err != nil {
				t.Error(err)
			}
		}()
	}

	got := waitFor(t, alice, func(p []Peer) bool { return len(p) == 1 })[0]
	if got.ID != "bobid" || got.Source != SourceLAN || len(got.Endpoints) != 1 ||
		got.Endpoints[0].String() != "lan:192.168.7.20:47480" {
		t.Fatalf("alice sees %+v", got)
	}
	got = waitFor(t, bob, func(p []Peer) bool { return len(p) == 1 })[0]
	if got.ID != "aliceid" || !slices.Equal(got.Caps, []string{"quic", "zstd"}) {
		t.Fatalf("bob sees %+v", got)
	}

	stopB() // sends a goodbye
	waitFor(t, alice, func(p []Peer) bool { return len(p) == 0 })
}

func TestAnnounceNeedsIDAndPort(t *testing.T) {
	for _, a := range []Announcement{{Port: 1}, {DeviceID: "x"}} {
		if _, err := (&LAN{}).Announce(a); err == nil {
			t.Fatalf("accepted %+v", a)
		}
	}
}
