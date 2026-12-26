package engine

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/peers"
)

// queueBed is a sender and a receiver whose transfers end when a test says
// so.
type queueBed struct {
	t    *testing.T
	ctx  context.Context
	a, b *Engine
	addr string
	dest string
	open chan struct{} // a receive ends for each value
}

func newQueueBed(t *testing.T, limits TransferLimits) *queueBed {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	q := &queueBed{t: t, ctx: ctx, a: newEngine(t), b: newEngine(t), dest: t.TempDir(), open: make(chan struct{}, 100)}
	pair(t, q.a, q.b)
	q.a.minRun = 0
	if err := q.a.SetTransferLimits(limits); err != nil {
		t.Fatal(err)
	}
	if err := q.b.SetTransferLimits(TransferLimits{}); err != nil {
		t.Fatal(err)
	}
	ln, err := q.b.Listen(ctx, "loopback:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	q.addr = "loopback:" + ln.Addr().String()
	go q.b.Receive(ctx, ln, ReceiveOptions{Dest: q.dest, Accept: func(*manifest.Manifest, peers.Peer) bool {
		select {
		case <-q.open:
			return true
		case <-ctx.Done():
			return false
		}
	}})
	return q
}

func (q *queueBed) send(name, priority, addr string) string {
	q.t.Helper()
	p := filepath.Join(q.t.TempDir(), name)
	os.WriteFile(p, []byte("content of "+name), 0o644)
	i, err := q.a.Send(q.ctx, SendRequest{Paths: []string{p}, Priority: priority, To: []Target{{Peer: "b", Addr: addr}}})
	if err != nil {
		q.t.Fatal(err)
	}
	return i.ID
}

func (q *queueBed) wait(what string, cond func() bool) {
	q.t.Helper()
	for !cond() {
		if q.ctx.Err() != nil {
			q.t.Fatalf("%s: %+v", what, q.a.Sessions())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func state(e *Engine, sid string) string {
	for _, s := range e.Sessions() {
		if s.ID == sid {
			if s.State == StateRunning && s.Direction == "send" && s.Peers[0].State == StateHeld {
				return StateHeld // a state of recipients
			}
			return s.State
		}
	}
	return ""
}

func (q *queueBed) is(sid, want string) {
	q.t.Helper()
	q.wait("never "+want, func() bool { return state(q.a, sid) == want })
}

func TestQueueOrder(t *testing.T) {
	q := newQueueBed(t, TransferLimits{Sends: 1})
	first := q.send("first", PriorityHigh, q.addr)
	low := q.send("low", PriorityLow, q.addr)
	n1 := q.send("n1", "", q.addr)
	n2 := q.send("n2", "", q.addr)
	high := q.send("high", PriorityHigh, q.addr)
	for _, s := range []string{low, n1, n2, high} {
		q.is(s, StateQueued)
	}
	if err := q.a.MoveToTop(n2); err != nil {
		t.Fatal(err)
	}
	if q.a.MoveToTop(first) == nil {
		t.Fatal("moved a running transfer")
	}
	for i, next := range []string{high, n2, n1, low} {
		q.open <- struct{}{}
		q.wait("wrong next", func() bool { return state(q.a, next) != StateQueued })
		for _, later := range []string{high, n2, n1, low}[i+1:] {
			if s := state(q.a, later); s != StateQueued {
				t.Fatalf("after %d: %s while an earlier one runs", i, s)
			}
		}
	}
	q.open <- struct{}{}
	q.is(low, StateCompleted)
	if err := q.a.Forget(); err != nil || len(q.a.Sessions()) != 0 {
		t.Fatalf("after clearing: %v %+v", err, q.a.Sessions())
	}
	if _, err := os.Stat(filepath.Join(q.dest, "low")); err != nil {
		t.Fatal("clearing the list removed a received file")
	}
}

func TestHighPriorityInterrupts(t *testing.T) {
	q := newQueueBed(t, TransferLimits{Sends: 2})
	normal := q.send("normal", "", q.addr)
	low := q.send("low", PriorityLow, q.addr)
	q.is(low, StateRunning)
	q.is(normal, StateRunning)
	high := q.send("high", PriorityHigh, q.addr)
	q.is(high, StateRunning)
	q.is(low, StateQueued)
	if s := state(q.a, normal); s != StateRunning {
		t.Fatal("interrupted the wrong one:", s)
	}
	for _, s := range q.a.Sessions() {
		if s.ID == low && (!s.Interrupted || s.Priority != PriorityLow || s.Error != "" || s.Peers[0].Error != "") {
			t.Fatalf("%+v", s)
		}
	}
	for range 4 { // one may go to the interrupted connection
		q.open <- struct{}{}
	}
	for _, s := range []string{high, normal, low} {
		q.is(s, StateCompleted)
	}
}

func TestQueuePauseCancelAndLimits(t *testing.T) {
	q := newQueueBed(t, TransferLimits{Sends: 1})
	first := q.send("first", "", q.addr)
	p := q.send("p", PriorityLow, q.addr)
	c := q.send("c", "", q.addr)
	q.is(c, StateQueued)
	if err := q.a.Pause(p); err != nil {
		t.Fatal(err)
	}
	q.is(p, StatePaused)
	if err := q.a.Cancel(c); err != nil {
		t.Fatal(err)
	}
	if s := state(q.a, c); s != "" {
		t.Fatal("canceled, but", s)
	}
	i, err := q.a.Resume(q.ctx, p)
	if err != nil || i.Priority != PriorityLow {
		t.Fatalf("%v: resumed with priority %q", err, i.Priority)
	}
	q.is(p, StateQueued)
	if q.a.SetTransferLimits(TransferLimits{Sends: -1}) == nil {
		t.Fatal("took a negative limit")
	}
	if err := q.a.SetTransferLimits(TransferLimits{Sends: 2}); err != nil {
		t.Fatal(err)
	}
	q.is(p, StateRunning)
	if q.a.TransferLimits().Sends != 2 {
		t.Fatal("limit not saved")
	}
	q.open <- struct{}{}
	q.open <- struct{}{}
	q.is(first, StateCompleted)
	q.is(p, StateCompleted)
}

// A device that is away, or that doesn't answer yet, must not hold up others.
func TestAwayDeviceTakesNoPlace(t *testing.T) {
	q := newQueueBed(t, TransferLimits{Sends: 1})
	q.a.cfg.AutoResume = true
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := "loopback:" + ln.Addr().String()
	ln.Close()
	q.send("away", PriorityHigh, dead)
	next := q.send("next", "", q.addr)
	q.is(next, StateHeld) // started, and its device hasn't answered
	third := q.send("third", "", q.addr)
	q.open <- struct{}{}
	q.open <- struct{}{}
	q.is(next, StateCompleted)
	q.is(third, StateCompleted)
}

// A receiver at its limit holds further transfers; each starts once there
// is room.
func TestReceiverLimit(t *testing.T) {
	q := newQueueBed(t, TransferLimits{})
	if err := q.b.SetTransferLimits(TransferLimits{Receives: 1}); err != nil {
		t.Fatal(err)
	}
	q.b.mu.Lock()
	blocker := &session{info: SessionInfo{ID: "x", Direction: "receive", State: StateRunning,
		Peers: []PeerState{{ID: "p", State: StateRunning}}}, cancel: func() {}}
	blocker.place.running = true
	q.b.sessions["x"] = blocker
	q.b.mu.Unlock()
	q.open <- struct{}{}
	s := q.send("s", "", q.addr)
	q.wait("not queued", func() bool { return state(q.b, s) == StateQueued })
	q.is(s, StateHeld)
	q.b.leave(blocker)
	q.is(s, StateCompleted)
}

// TestCloseWaitsForSessions: once Close returns, no session still writes to
// the state directory (an anonymous engine deletes it).
func TestCloseWaitsForSessions(t *testing.T) {
	q := newQueueBed(t, TransferLimits{Sends: 2})
	q.a.cfg.AutoResume = true
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := "loopback:" + ln.Addr().String()
	ln.Close()
	for _, n := range []string{"a", "b", "c", "d"} { // two run, two wait for a place
		q.send(n, "", dead)
	}
	q.a.Close()
	for _, i := range q.a.Sessions() {
		if active(i.State) {
			t.Errorf("%s is still %s after Close", i.ID, i.State)
		}
	}
}
