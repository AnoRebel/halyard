package transport

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// cuttable is a socket whose network can be "lost": once cut, every packet
// it sends or receives is dropped, like an interface that went away.
type cuttable struct {
	net.PacketConn
	cut    atomic.Bool
	wr, rd atomic.Int64
}

func (c *cuttable) WriteTo(p []byte, a net.Addr) (int, error) {
	if c.cut.Load() {
		return len(p), nil
	}
	c.wr.Add(1)
	return c.PacketConn.WriteTo(p, a)
}

func (c *cuttable) ReadFrom(p []byte) (int, net.Addr, error) {
	for {
		n, a, err := c.PacketConn.ReadFrom(p)
		if err != nil || !c.cut.Load() {
			c.rd.Add(1)
			return n, a, err
		}
	}
}

// A transfer continues on a new local address: Migrate probes a fresh
// socket and switches to it mid-transfer, then the old network goes away.
// (A path that is already dead with data in flight cannot be probed:
// quic-go sends path probes only when not congestion-limited. That case is
// covered by re-dial and resume.)
func TestQUICMigrationContinuesTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var socks []*cuttable
	q := NewQUIC("lan")
	q.ListenPacket = func() (net.PacketConn, error) {
		pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return nil, err
		}
		c := &cuttable{PacketConn: pc}
		socks = append(socks, c)
		return c, nil
	}
	ln, err := q.Listen(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	data := make([]byte, 32<<20)
	rand.Read(data)
	got := make(chan []byte, 1)
	half, migrated := make(chan struct{}), make(chan struct{})
	go func() {
		c, err := ln.Accept()
		if err != nil {
			got <- nil
			return
		}
		defer c.Close()
		buf := make([]byte, len(data))
		if _, err := io.ReadFull(c, buf[:1<<20]); err != nil {
			got <- nil
			return
		}
		close(half)
		<-migrated // flow control holds the rest at the sender meanwhile
		if _, err := io.ReadFull(c, buf[1<<20:]); err != nil {
			got <- nil
			return
		}
		got <- buf
	}()

	c, err := q.Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	before := c.LocalAddr().String()
	go c.Write(data)

	<-half
	if err := c.(Migrator).Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	socks[0].cut.Store(true) // the old network is gone
	close(migrated)
	if b := <-got; !bytes.Equal(b, data) {
		t.Fatal("transfer did not complete byte-identically after migration")
	}
	if len(socks) != 2 || socks[1].LocalAddr().String() == before {
		t.Fatalf("no new local address: %d sockets", len(socks))
	}
	if n := socks[1].wr.Load(); n < 1000 {
		t.Fatalf("only %d packets on the new path", n)
	}
}

// Migrate fails cleanly when the new path does not work either, and the
// listener's side cannot start a migration.
func TestQUICMigrationFailures(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	q := NewQUIC("lan")
	var n int
	q.ListenPacket = func() (net.PacketConn, error) {
		pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		c := &cuttable{PacketConn: pc}
		n++
		c.cut.Store(n > 1) // every new path is dead
		return c, err
	}
	ln, err := q.Listen(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); accepted <- c }()
	c, err := q.Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("x"))
	srv := <-accepted
	defer srv.Close()
	if err := c.(Migrator).Migrate(ctx); err == nil {
		t.Fatal("migration to a dead path succeeded")
	}
	if err := srv.(Migrator).Migrate(ctx); !errors.Is(err, ErrNoMigration) {
		t.Fatalf("listener side: %v", err)
	}
	// Still usable on the old path.
	if _, err := c.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2)
	if _, err := io.ReadFull(srv, buf); err != nil || string(buf) != "xy" {
		t.Fatalf("old path broken after failed migration: %q %v", buf, err)
	}
}
