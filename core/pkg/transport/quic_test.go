package transport

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net"
	"testing"
	"time"
)

func quicPair(t *testing.T) (dialed, accepted net.Conn) {
	t.Helper()
	q := NewQUIC("lan")
	ln, err := q.Listen(context.Background(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	ch := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			t.Error(err)
		}
		ch <- c
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, err := q.Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return d, <-ch
}

// Data written right before Close still arrives in full, then EOF.
func TestQUICDeliversBeforeClose(t *testing.T) {
	d, a := quicPair(t)
	defer a.Close()
	payload := make([]byte, 3<<20)
	rand.Read(payload)
	go func() {
		d.Write(payload)
		d.Close()
	}()
	got, err := io.ReadAll(a)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %d bytes, want %d", len(got), len(payload))
	}
	// And the other direction.
	d2, a2 := quicPair(t)
	go func() { a2.Write([]byte("reply")); a2.Close() }()
	if b, _ := io.ReadAll(d2); string(b) != "reply" {
		t.Fatalf("reply %q", b)
	}
	d2.Close()
}

func TestQUICChannelBindingAndClose(t *testing.T) {
	d, a := quicPair(t)
	type binder interface{ ChannelBinding() ([]byte, error) }
	bd, err1 := d.(binder).ChannelBinding()
	ba, err2 := a.(binder).ChannelBinding()
	if err1 != nil || err2 != nil || len(bd) != 32 || !bytes.Equal(bd, ba) {
		t.Fatalf("bindings %x %x (%v %v)", bd, ba, err1, err2)
	}
	// Close unblocks a Read waiting for data that never comes.
	done := make(chan error, 1)
	go func() { _, err := a.Read(make([]byte, 1)); done <- err }()
	time.Sleep(50 * time.Millisecond)
	a.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("read succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not unblock Read")
	}
	d.Close()
}

// TestQUICCloseWaitsForPeer: once Close returns, the data it was given has
// reached the peer, even if the connection is torn down right after (as on
// process exit).
func TestQUICCloseWaitsForPeer(t *testing.T) {
	for i := 0; i < 5; i++ {
		d, a := quicPair(t)
		payload := make([]byte, 1<<20)
		rand.Read(payload)
		go func() {
			a.Write(payload)
			a.Close()
			a.(*streamConn).conn.CloseWithError(0, "process exit")
		}()
		got := make([]byte, len(payload))
		if _, err := io.ReadFull(d, got); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		d.Close() // the peer closes after reading, as a session does
		if !bytes.Equal(got, payload) {
			t.Fatalf("run %d: payload differs", i)
		}
	}
}

// Closing must end a Write that waits for the peer to read (e.g. pausing).
func TestCloseEndsBlockedWrite(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	q := NewQUIC("lan")
	ln, err := q.Listen(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for range 20 {
		accepted := make(chan net.Conn, 1)
		go func() { c, _ := ln.Accept(); accepted <- c }()
		c, err := q.Dial(ctx, ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		peer := <-accepted // never reads
		ended := make(chan error, 1)
		go func() {
			_, err := c.Write(make([]byte, 32<<20))
			ended <- err
		}()
		time.Sleep(20 * time.Millisecond)
		go peer.Close()
		go c.Close()
		select {
		case err := <-ended:
			if err == nil {
				t.Fatal("the write succeeded without a reader")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the write still waits after Close")
		}
	}
}
