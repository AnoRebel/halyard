package engine

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// End-to-end matrix (discovery-and-transports 7.1). Besides the cases here:
// relay only: TestRelayOnly; overlay (fake tailscale CLI, send by source):
// cmd/halyard TestPeersAndSendBySource; path cut and restored (re-dial and
// resume): TestCutPathResumes; ordered fallback: TestPathSelection.

// LAN only, internet blocked: the rendezvous server is gone, and a LAN
// transfer still works.
func TestMatrixLANOnlyInternetBlocked(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	srv := rvstub.New(rvstub.Options{})
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	withRendezvous(t, ctx, a, srv)
	srv.Close() // no internet

	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	go b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest})
	src, data := randomFile(t, 1<<20)
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: "lan:" + ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != StateCompleted || f.Peers[0].Path != "lan" {
		t.Fatalf("%+v", f)
	}
	if out, _ := os.ReadFile(filepath.Join(dest, "big.bin")); !bytes.Equal(out, data) {
		t.Fatal("received file differs")
	}
	if r, err := a.Send(ctx, SendRequest{Text: "x", To: []Target{{Peer: "b", Addr: rendezvous.TransportRelay + ":" + b.Identity().ID()}}}); err == nil {
		if f, _ := a.Wait(ctx, r.ID); f.State == StateCompleted {
			t.Fatal("relay worked without a server")
		}
	}
}

// slowSock paces packets (so the transfer outlasts a network check) and can
// be cut.
type slowSock struct {
	net.PacketConn
	cut atomic.Bool
	wr  atomic.Int64
}

func (s *slowSock) WriteTo(p []byte, a net.Addr) (int, error) {
	if s.cut.Load() {
		return len(p), nil
	}
	time.Sleep(time.Millisecond)
	s.wr.Add(1)
	return s.PacketConn.WriteTo(p, a)
}

func (s *slowSock) ReadFrom(p []byte) (int, net.Addr, error) {
	for {
		n, a, err := s.PacketConn.ReadFrom(p)
		if err != nil || !s.cut.Load() {
			return n, a, err
		}
	}
}

// Network switch: the sender's addresses change mid-transfer, the engine
// migrates its QUIC connection to a new socket, the old one goes dead, and
// the transfer finishes on the new path without restarting.
func TestMatrixNetworkSwitchMigrates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var mu sync.Mutex
	var socks []*slowSock
	q := transport.NewQUIC("lan")
	q.ListenPacket = func() (net.PacketConn, error) {
		pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		s := &slowSock{PacketConn: pc}
		mu.Lock()
		socks = append(socks, s)
		mu.Unlock()
		return s, err
	}
	reg := &transport.Registry{}
	reg.Add(transport.Loopback{}, DialTimeout)
	reg.Add(q, DialTimeout)
	a, err := New(Config{StateDir: t.TempDir(), FileKeyStore: true, Chunking: small, Transports: reg})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	addrs := []string{"192.168.1.5/24"}
	a.netAddrs = func() []string { mu.Lock(); defer mu.Unlock(); return addrs }
	b := newEngine(t)
	pair(t, a, b)

	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	go b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest})
	src, data := randomFile(t, 6<<20)
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: "lan:" + ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		for {
			mu.Lock()
			ok := cond()
			mu.Unlock()
			if ok {
				return
			}
			if ctx.Err() != nil {
				t.Fatalf("%s: %d sockets, session %+v", what, len(socks), a.Sessions())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	// The transfer is under way when the network changes.
	waitFor("no transfer", func() bool { return len(socks) == 1 && socks[0].wr.Load() > 300 })
	mu.Lock()
	addrs = []string{"10.0.0.7/8"} // Wi-Fi to cellular
	mu.Unlock()
	// Once the new path carries data, the old network goes away.
	waitFor("never migrated", func() bool { return len(socks) == 2 && socks[1].wr.Load() > 50 })
	if f := a.Sessions()[0]; f.State != StateRunning {
		t.Fatalf("finished before the switch: %+v", f)
	}
	socks[0].cut.Store(true)
	f, _ := a.Wait(ctx, info.ID)
	if f.State != StateCompleted || f.Peers[0].Path != "lan" {
		t.Fatalf("%+v", f)
	}
	if out, _ := os.ReadFile(filepath.Join(dest, "big.bin")); !bytes.Equal(out, data) {
		t.Fatal("received file differs")
	}
}
