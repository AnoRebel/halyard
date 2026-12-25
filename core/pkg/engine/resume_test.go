package engine

import (
	"bytes"
	"context"
	"errors"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// flaky is loopback whose path can be cut (open connections drop, dials
// fail) and restored. It counts the bytes the sender writes.
type flaky struct {
	transport.Loopback
	mu      sync.Mutex
	down    bool
	conns   []net.Conn
	written atomic.Int64
	onWrite func(total int64) // called after each write
}

func (f *flaky) Dial(ctx context.Context, addr string) (net.Conn, error) {
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down {
		return nil, errors.New("network unreachable")
	}
	c, err := f.Loopback.Dial(ctx, addr)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.conns = append(f.conns, c)
	f.mu.Unlock()
	return &countConn{Conn: c, f: f}, nil
}

func (f *flaky) set(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
	if down {
		for _, c := range f.conns {
			c.Close()
		}
		f.conns = nil
	}
}

type countConn struct {
	net.Conn
	f *flaky
}

func (c *countConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	total := c.f.written.Add(int64(n))
	if c.f.onWrite != nil {
		c.f.onWrite(total)
	}
	return n, err
}

func flakyEngine(t *testing.T, f *flaky, autoResume bool) *Engine {
	t.Helper()
	reg := &transport.Registry{}
	reg.Add(f, DialTimeout)
	e, err := New(Config{StateDir: t.TempDir(), FileKeyStore: true, Chunking: small, Transports: reg, AutoResume: autoResume})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func randomFile(t *testing.T, size int) (string, []byte) {
	t.Helper()
	data := make([]byte, size)
	r := rand.New(rand.NewPCG(7, 7))
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	src := filepath.Join(t.TempDir(), "big.bin")
	os.WriteFile(src, data, 0o644)
	return src, data
}

// The path is cut mid-transfer and restored: the sender re-dials, the
// receiver asks only for what it is missing, and the file arrives intact.
func TestCutPathResumes(t *testing.T) {
	f := &flaky{}
	a, b := flakyEngine(t, f, false), newEngine(t)
	pair(t, a, b)
	src, data := randomFile(t, 4<<20)
	var once sync.Once
	f.onWrite = func(total int64) {
		if total > int64(len(data))/2 {
			once.Do(func() {
				go func() {
					f.set(true) // the network is gone
					time.Sleep(1500 * time.Millisecond)
					f.set(false) // and back
				}()
			})
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	dest := t.TempDir()
	go b.Receive(ctx, ln, ReceiveOptions{Dest: dest})
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	final, _ := a.Wait(ctx, info.ID)
	if final.State != StateCompleted {
		t.Fatalf("sender: %+v", final)
	}
	out, _ := os.ReadFile(filepath.Join(dest, "big.bin"))
	if !bytes.Equal(out, data) {
		t.Fatal("received file differs")
	}
	t.Logf("sent %d bytes for a %d-byte file", f.written.Load(), len(data))
	// Restarting from zero would send ~1.5x the file.
	if w := f.written.Load(); w > int64(len(data))*6/5 {
		t.Fatalf("sent %d bytes for a %d-byte file: verified chunks were sent again", w, len(data))
	}
}

// With AutoResume, a recipient that is unreachable from the start waits
// (state "waiting") and the session completes once a path returns.
func TestAutoResumeWhenPathReturns(t *testing.T) {
	t.Run("engine setting", func(t *testing.T) { whenPathReturns(t, true, false) })
	t.Run("one send", func(t *testing.T) { whenPathReturns(t, false, true) })
}

func whenPathReturns(t *testing.T, autoResume, wait bool) {
	f := &flaky{}
	a, b := flakyEngine(t, f, autoResume), newEngine(t)
	pair(t, a, b)
	f.set(true)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	got := make(chan SessionInfo, 1)
	go func() { i, _ := b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: t.TempDir()}); got <- i }()
	info, err := a.Send(ctx, SendRequest{Text: "hello", Wait: wait, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	waiting := false
	for range 50 {
		if s := a.Sessions(); s[0].Peers[0].State == StateWaiting {
			waiting = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !waiting {
		t.Fatalf("recipient never waiting: %+v", a.Sessions())
	}
	f.set(false)
	if final, _ := a.Wait(ctx, info.ID); final.State != StateCompleted {
		t.Fatalf("sender: %+v", final)
	}
	if ri := <-got; ri.Text == nil || ri.Text.Data != "hello" {
		t.Fatalf("receiver: %+v", ri)
	}
}

// Cancelling a running receive ends it on both sides: the sender, which
// reconnects by itself, must not start it again from the beginning.
func TestCancelReceiveStopsSender(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	src, _ := randomFile(t, 32<<20)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	dest := t.TempDir()
	evs, stop := b.events.Subscribe(256)
	defer stop()
	go b.Receive(ctx, ln, ReceiveOptions{Dest: dest})
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	for ev := range evs {
		if ev.Kind == events.Progress {
			break
		}
	}
	if err := b.Cancel(info.ID); err != nil {
		t.Fatal(err)
	}
	if final, err := a.Wait(ctx, info.ID); err != nil || final.State != StateDeclined {
		t.Fatalf("sender: %+v %v", final, err)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

// Cancel stops a session for good: a paused send loses its outbox and a
// partial receive its journal and part files, on both sides.
func TestCancelDeletesSavedState(t *testing.T) {
	f := &flaky{}
	a, b := flakyEngine(t, f, false), newEngine(t)
	pair(t, a, b)
	src, data := randomFile(t, 4<<20)
	var once sync.Once
	f.onWrite = func(total int64) {
		if total > int64(len(data))/2 {
			once.Do(func() { f.set(true) }) // the network is gone for good
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	dest := t.TempDir()
	go b.Receive(ctx, ln, ReceiveOptions{Dest: dest})
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	// The receiver notices the dead link and keeps its partial data; the
	// sender is still retrying, so cancelling it stops a running session.
	deadline := time.Now().Add(30 * time.Second)
	for {
		if s := b.Sessions(); len(s) == 1 && s[0].State != StateRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("receiver never paused: %+v", b.Sessions())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if entries, _ := os.ReadDir(dest); len(entries) == 0 {
		t.Fatal("no partial data to delete")
	}

	evs, stop := b.events.Subscribe(4)
	defer stop()
	for _, e := range []*Engine{a, b} {
		if err := e.Cancel(info.ID); err != nil {
			t.Fatal(err)
		}
		if s := e.Sessions(); len(s) != 0 {
			t.Fatalf("still listed after cancel: %+v", s)
		}
		if err := e.Cancel(info.ID); err == nil {
			t.Fatal("cancelled twice")
		}
	}
	if _, err := a.Resume(ctx, info.ID); err == nil {
		t.Fatal("a cancelled send resumed")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("partial data left behind: %v", entries)
	}
	if ev := <-evs; ev.Kind != events.Canceled || ev.Session != info.ID || ev.Direction != "receive" {
		t.Fatalf("event: %+v", ev)
	}
	if err := a.Cancel("../../etc"); err == nil {
		t.Fatal("unsafe id accepted")
	}
}

// The sender pauses: the receiver is paused too, not failed, and one that
// waits for a single transfer goes on waiting until it is complete.
func TestReceiverWaitsWhileSenderIsPaused(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	src, data := randomFile(t, 8<<20)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ln, _ := b.Listen(ctx, "")
	dest := t.TempDir()
	states, end := make(chan SessionInfo, 4), make(chan SessionInfo, 1)
	go func() {
		i, _ := b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest, Persist: true, OnDone: func(i SessionInfo) { states <- i }})
		end <- i
	}()
	evs, off := a.Events(1024)
	defer off()
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	for ev := range evs {
		if ev.Kind == events.Progress {
			a.Pause(info.ID)
			break
		}
	}
	if i := <-states; i.State != StatePaused || i.Peers[0].State != StatePaused || i.Error != "" || i.Peers[0].Error != "" || !i.EndedAt.IsZero() {
		t.Fatalf("receiver, while paused: %+v", i)
	}
	select {
	case i := <-end:
		t.Fatalf("stopped receiving: %+v", i)
	case <-time.After(100 * time.Millisecond):
	}
	before := a.Sessions()[0].Peers[0].Bytes
	go func() {
		if _, err := a.Resume(ctx, info.ID); err != nil {
			t.Error(err)
		}
	}()
	// Progress goes on from what the receiver has, and reaches the total.
	for ev := range evs {
		if ev.Peer != "" && ev.Kind == events.Started {
			if ev.Bytes == 0 || ev.Bytes > before {
				t.Errorf("goes on from %d; it had sent %d", ev.Bytes, before)
			}
			break
		}
	}
	if i := <-end; i.State != StateCompleted || i.Peers[0].Bytes != int64(len(data)) {
		t.Fatalf("receiver: %+v", i)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != StateCompleted || f.Peers[0].Bytes != int64(len(data)) {
		t.Fatalf("sender: %+v", f)
	}
	if out, _ := os.ReadFile(filepath.Join(dest, "big.bin")); !bytes.Equal(out, data) {
		t.Fatal("received file differs")
	}
}
