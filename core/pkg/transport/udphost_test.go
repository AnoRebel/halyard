package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
)

// restrictedNAT drops packets from addresses this side has not sent to, like
// an address-restricted NAT's filtering. (Loopback has no address
// translation, so the STUN-reported address is the local one.)
type restrictedNAT struct {
	net.PacketConn
	mu   sync.Mutex
	sent map[string]bool
}

func behindNAT(t *testing.T) *UDPHost {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := NewUDPHost(&restrictedNAT{PacketConn: pc, sent: map[string]bool{}})
	t.Cleanup(func() { h.Close() })
	return h
}

func (n *restrictedNAT) WriteTo(b []byte, a net.Addr) (int, error) {
	n.mu.Lock()
	n.sent[a.String()] = true
	n.mu.Unlock()
	return n.PacketConn.WriteTo(b, a)
}

func (n *restrictedNAT) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		c, a, err := n.PacketConn.ReadFrom(b)
		if err != nil {
			return c, a, err
		}
		n.mu.Lock()
		ok := n.sent[a.String()]
		n.mu.Unlock()
		if ok {
			return c, a, nil
		}
	}
}

func TestHolePunch(t *testing.T) {
	stunAddr, stop, err := rvstub.STUN()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for _, tc := range []struct {
		name       string
		peerPunch  bool
		wantDirect bool
	}{
		{"both punch: direct", true, true},
		{"peer does not punch: fallback", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := behindNAT(t), behindNAT(t)
			ra, err := a.Reflexive(ctx, stunAddr)
			if err != nil {
				t.Fatal(err)
			}
			rb, err := b.Reflexive(ctx, stunAddr)
			if err != nil {
				t.Fatal(err)
			}
			if ra.Port() != uint16(a.LocalAddr().(*net.UDPAddr).Port) {
				t.Fatalf("reflexive %v, local %v", ra, a.LocalAddr())
			}
			ln, err := b.Listen()
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			go func() {
				c, err := ln.Accept()
				if err == nil {
					io.Copy(c, c) // echo
					c.Close()
				}
			}()
			if tc.peerPunch {
				b.Punch([]netip.AddrPort{ra})
			}
			dctx, dcancel := context.WithTimeout(ctx, 3*time.Second)
			defer dcancel()
			c, err := a.DialAny(dctx, []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9"), rb})
			if !tc.wantDirect {
				if !errors.Is(err, ErrPunchFailed) {
					t.Fatalf("want ErrPunchFailed, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			c.Write([]byte("through the NAT"))
			got := make([]byte, 15)
			if _, err := io.ReadFull(c, got); err != nil || string(got) != "through the NAT" {
				t.Fatalf("echo %q %v", got, err)
			}
			c.Close()
		})
	}
}
