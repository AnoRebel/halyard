package discovery

import (
	"errors"
	"net"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/enbility/zeroconf/v3/api"
)

// record notes the interface chosen for each packet, and the index passed on.
type record struct {
	api.PacketConn
	set  int
	sent [][2]int
}

func (r *record) SetMulticastInterface(i *net.Interface) error { r.set = i.Index; return nil }
func (r *record) WriteTo(b []byte, ifIndex int, _ net.Addr) (int, error) {
	r.sent = append(r.sent, [2]int{r.set, ifIndex})
	return len(b), nil
}

func TestIfaceConnPicksTheInterface(t *testing.T) {
	r := &record{}
	c := &ifaceConn{PacketConn: r, ifaces: &bus{}} // bus: interface 1 only
	if _, err := c.WriteTo([]byte("x"), 1, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.sent, [][2]int{{1, 0}}) {
		t.Fatalf("sent %v, want interface 1 set and no index passed on", r.sent)
	}
	if _, err := c.WriteTo([]byte("x"), 9, nil); !errors.Is(err, syscall.ENXIO) {
		t.Fatalf("a gone interface: %v", err)
	}
}

func TestFollowAddrs(t *testing.T) {
	var mu sync.Mutex
	var now, log []string
	set := func(ips ...string) { mu.Lock(); now = ips; mu.Unlock() }
	note := func(s string) { mu.Lock(); log = append(log, s); mu.Unlock() }
	fail := true
	stop := followAddrs(func() []string { mu.Lock(); defer mu.Unlock(); return now }, time.Millisecond, func(ips []string) (func(), error) {
		if fail { // the first try fails: it must be tried again
			fail = false
			return nil, errors.New("no")
		}
		note("+" + ips[0])
		return func() { note("-" + ips[0]) }, nil
	})
	until := func(want ...string) {
		t.Helper()
		for range 2000 {
			mu.Lock()
			ok := slices.Equal(log, want)
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("log %v, want %v", log, want)
	}
	time.Sleep(5 * time.Millisecond)
	until() // no address: nothing announced
	set("10.0.0.2")
	until("+10.0.0.2")
	set("10.0.0.3")
	until("+10.0.0.2", "-10.0.0.2", "+10.0.0.3")
	stop()
	stop()
	until("+10.0.0.2", "-10.0.0.2", "+10.0.0.3", "-10.0.0.3")
}
