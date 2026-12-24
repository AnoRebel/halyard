package discovery

import (
	"fmt"
	"net"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/enbility/zeroconf/v3"
	"github.com/enbility/zeroconf/v3/api"
	"github.com/wlynxg/anet"
)

// Android doesn't let apps list network interfaces the way Go (and so the
// mDNS library) does. These replace the library's own interface lookups with
// anet's, which works there. They work everywhere, but only Android uses
// them (platform in lan_android.go).

// anetIfaces lists the interfaces mDNS can use.
type anetIfaces struct{}

func (anetIfaces) MulticastInterfaces() []net.Interface {
	ifs, _ := anet.Interfaces()
	return slices.DeleteFunc(ifs, func(i net.Interface) bool {
		return i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&net.FlagLoopback != 0
	})
}

// anetIPs are the addresses to announce: those of the interfaces above.
func anetIPs() []string {
	var out []string
	for _, i := range (anetIfaces{}).MulticastInterfaces() {
		as, _ := anet.InterfaceAddrsByInterface(&i)
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
				out = append(out, n.IP.String())
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ifaceConns makes connections that pick the outgoing interface themselves,
// where the library would look it up by index.
type ifaceConns struct {
	api.ConnectionFactory
	ifaces api.InterfaceProvider
}

func newIfaceConns(p api.InterfaceProvider) api.ConnectionFactory {
	return ifaceConns{zeroconf.NewConnectionFactory(), p}
}

func (f ifaceConns) CreateIPv4Conn(ifs []net.Interface) (api.PacketConn, error) {
	return f.wrap(f.ConnectionFactory.CreateIPv4Conn(ifs))
}

func (f ifaceConns) CreateIPv6Conn(ifs []net.Interface) (api.PacketConn, error) {
	return f.wrap(f.ConnectionFactory.CreateIPv6Conn(ifs))
}

func (f ifaceConns) wrap(c api.PacketConn, err error) (api.PacketConn, error) {
	if err != nil {
		return nil, err
	}
	return &ifaceConn{PacketConn: c, ifaces: f.ifaces}, nil
}

type ifaceConn struct {
	api.PacketConn
	ifaces api.InterfaceProvider
	mu     sync.Mutex // the chosen interface belongs to the socket, not the packet
}

func (c *ifaceConn) WriteTo(b []byte, ifIndex int, dst net.Addr) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ifIndex != 0 {
		ifs := c.ifaces.MulticastInterfaces()
		i := slices.IndexFunc(ifs, func(i net.Interface) bool { return i.Index == ifIndex })
		if i < 0 { // the library drops an interface on this error, and tries it again later
			return 0, fmt.Errorf("interface index %d: %w", ifIndex, syscall.ENXIO)
		}
		if err := c.SetMulticastInterface(&ifs[i]); err != nil {
			return 0, fmt.Errorf("set multicast interface %s: %w", ifs[i].Name, err)
		}
	}
	return c.PacketConn.WriteTo(b, 0, dst)
}

// addrPoll is how often a followed announcement checks the addresses.
const addrPoll = 5 * time.Second

// followAddrs keeps an announcement up with the device's addresses: register
// runs again when they change (Wi-Fi joined, or another network), and not at
// all while there are none. stop ends it.
func followAddrs(addrs func() []string, every time.Duration, register func(ips []string) (func(), error)) (stop func()) {
	quit, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		var last []string
		off := func() {}
		defer func() { off() }()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			if now := addrs(); !slices.Equal(now, last) {
				off()
				off, last = func() {}, nil
				if len(now) > 0 {
					if o, err := register(now); err == nil { // else: again at the next tick
						off, last = o, now
					}
				}
			}
			select {
			case <-quit:
				return
			case <-t.C:
			}
		}
	}()
	return sync.OnceFunc(func() { close(quit); <-ended })
}
