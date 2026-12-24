package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/transport"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// laneListener counts the connections it accepts and can cut the extra ones.
type laneListener struct {
	net.Listener
	n        atomic.Int32
	cutAfter int64 // bytes an extra connection may carry; 0 means all
}

func (l *laneListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil && l.n.Add(1) > 1 && l.cutAfter > 0 {
		return &cutConn{Conn: c, left: l.cutAfter}, nil
	}
	return c, err
}

type cutConn struct {
	net.Conn
	left int64
	once sync.Once
}

func (c *cutConn) ChannelBinding() ([]byte, error) {
	return c.Conn.(interface{ ChannelBinding() ([]byte, error) }).ChannelBinding()
}

func (c *cutConn) Read(b []byte) (int, error) {
	if atomic.LoadInt64(&c.left) <= 0 {
		c.once.Do(func() { go c.Conn.Close() })
		return 0, net.ErrClosed
	}
	n, err := c.Conn.Read(b)
	atomic.AddInt64(&c.left, -int64(n))
	return n, err
}

func TestLanes(t *testing.T) {
	data := make([]byte, 24<<20)
	rand.Read(data)
	src := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		cut   int64
		plain bool // the receiver takes no lanes, like an older version
		conns func(int32) bool
	}{
		"used":   {conns: func(n int32) bool { return n > 1 }},
		"broken": {cut: 700_000, conns: func(n int32) bool { return n > 1 }},
		"older":  {plain: true, conns: func(n int32) bool { return n == 1 }},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			a, b := newEngine(t), newEngine(t)
			a.cfg.Chunking = chunk.Params{} // pieces of the usual size
			pair(t, a, b)
			ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := ln.Addr().String()
			l := ln
			count := &laneListener{Listener: l.Listener, cutAfter: c.cut}
			var in net.Listener = &Listener{Listener: count, Transport: l.Transport}
			if c.plain {
				in = count // its transport is unknown, so it offers no lanes
			}
			dest := t.TempDir()
			go b.Receive(ctx, in, ReceiveOptions{Dest: dest})
			info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: "lan:" + addr}}})
			if err != nil {
				t.Fatal(err)
			}
			f, _ := a.Wait(ctx, info.ID)
			if f.State != StateCompleted || f.Peers[0].Bytes != int64(len(data)) {
				t.Fatalf("%+v", f)
			}
			if got, _ := os.ReadFile(filepath.Join(dest, "big.bin")); !bytes.Equal(got, data) {
				t.Fatal("received file differs")
			}
			if n := count.n.Load(); !c.conns(n) {
				t.Fatalf("%d connections", n)
			}
		})
	}
}

// Only the sender of a running session may add connections to it.
func TestLaneRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a, b, c := newEngine(t), newEngine(t), newEngine(t)
	pair(t, a, b)
	pair(t, c, b)
	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	joined := make(chan struct{}, 9)
	leave := b.takeLanes("s1", a.id.Public(), func(w *wire.Conn) { joined <- struct{}{}; w.Recv() })
	dial := func(e *Engine, sid string) error {
		w, err := e.dialLane(ctx, transport.NewQUIC("lan"), addr, sid, b.id.Public())
		if err == nil {
			defer w.Close()
			select {
			case <-joined:
			case <-time.After(3 * time.Second):
				err = context.DeadlineExceeded
			}
		}
		return err
	}
	if err := dial(a, "s1"); err != nil {
		t.Fatal("the sender was refused:", err)
	}
	if dial(c, "s1") == nil {
		t.Fatal("another paired device joined")
	}
	if dial(a, "s2") == nil {
		t.Fatal("joined a session that isn't running")
	}
	leave()
	if dial(a, "s1") == nil {
		t.Fatal("joined a session that ended")
	}
}
