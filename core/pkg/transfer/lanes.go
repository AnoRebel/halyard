package transfer

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// Lanes are extra connections that carry chunks of one session. Loss on one
// connection slows only that one, and every lane encrypts, decrypts and
// verifies on its own goroutine.
//
//	S→R lane   {id}      first message on a lane
//	R→S ready  {}        the lane belongs to the running session
//	S→R chunk frames, then "sent" {round} for every round it took part in
//
// The session's own connection then says "sent" {round, lanes}; the receiver
// waits for those lanes' "sent" before it asks for what is missing. So a lane
// that breaks costs nothing but its chunks, which are asked for again.

const (
	// MaxLanes is how many lanes a session uses at most, besides its own
	// connection.
	MaxLanes = 3
	// laneMinBytes is the least left to send for which lanes are opened.
	laneMinBytes = 4 << 20
)

type laneMsg struct {
	ID int `json:"id"`
}

type sentMsg struct {
	Round int   `json:"round,omitempty"`
	Lanes []int `json:"lanes,omitempty"`
}

// laneSender hands out the chunks of a round to the session's connection and
// its lanes.
type laneSender struct {
	s        *Sender
	compress bool
	progress func(chunk int) // chunk was sent; safe for concurrent use

	mu    sync.Mutex
	lanes map[int]*wire.Conn
	cur   *sendRound
}

type sendRound struct {
	n    int
	wg   sync.WaitGroup // lanes at work
	mu   sync.Mutex
	need []byte
	next int
	err  error // reading a source failed: every lane stops
	done []int // lanes that said "sent"
}

// take returns the next chunk to send, or -1.
func (r *sendRound) take(chunks int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ; r.err == nil && r.next < chunks; r.next++ {
		if bit(r.need, r.next) {
			r.next++
			return r.next - 1
		}
	}
	return -1
}

// send sends chunks on c until none are left. It fails when c does.
func (ls *laneSender) send(ctx context.Context, r *sendRound, c *wire.Conn) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		i := r.take(len(ls.s.Manifest.Chunks))
		if i < 0 {
			return nil
		}
		raw, err := ls.s.readChunk(i)
		if err != nil {
			r.mu.Lock()
			r.err = err
			r.mu.Unlock()
			return nil
		}
		flags, payload := ls.s.Codec.Seal(raw, ls.compress, ls.s.Key, uint64(i))
		if err := c.SendChunk(wire.Chunk{Index: uint64(i), Flags: flags, Payload: payload}); err != nil {
			return err
		}
		ls.progress(i)
	}
}

// work runs lane id for the rest of round r. Callers hold ls.mu.
func (ls *laneSender) work(ctx context.Context, r *sendRound, id int, c *wire.Conn) {
	r.wg.Go(func() {
		err := ls.send(ctx, r, c)
		if err == nil {
			err = c.Send("sent", sentMsg{Round: r.n})
		}
		if err != nil {
			ls.drop(id)
			return
		}
		r.mu.Lock()
		r.done = append(r.done, id)
		r.mu.Unlock()
	})
}

func (ls *laneSender) drop(id int) {
	ls.mu.Lock()
	c := ls.lanes[id]
	delete(ls.lanes, id)
	ls.mu.Unlock()
	if c != nil {
		go c.Close() // closing may wait for the peer
	}
}

// open connects lanes 1 to n in the background; each joins the running round.
func (ls *laneSender) open(ctx context.Context, n int, dial func(context.Context) (*wire.Conn, error)) {
	for id := 1; id <= n; id++ {
		go func() {
			c, err := dial(ctx)
			if err != nil {
				return
			}
			if err = c.Send("lane", laneMsg{ID: id}); err == nil {
				var f wire.Frame
				if f, err = c.Recv(); err == nil && f.Kind != "ready" {
					err = fmt.Errorf("transfer: unexpected %q", f.Kind)
				}
			}
			ls.mu.Lock()
			if err != nil || ctx.Err() != nil {
				ls.mu.Unlock()
				c.Close()
				return
			}
			ls.lanes[id] = c
			if ls.cur != nil {
				ls.work(ctx, ls.cur, id, c)
			}
			ls.mu.Unlock()
			c.Recv() // nothing follows: it returns when the lane ends
			ls.drop(id)
		}()
	}
}

// round sends every chunk in need, on c and the lanes.
func (ls *laneSender) round(ctx context.Context, n int, need []byte, c *wire.Conn) error {
	r := &sendRound{n: n, need: need}
	ls.mu.Lock()
	ls.cur = r
	for id, l := range ls.lanes {
		ls.work(ctx, r, id, l)
	}
	ls.mu.Unlock()
	err := ls.send(ctx, r, c)
	ls.mu.Lock()
	ls.cur = nil // no lane joins this round any more
	ls.mu.Unlock()
	if err != nil {
		return err // the caller closes the lanes
	}
	r.wg.Wait()
	if r.err != nil {
		return r.err
	}
	if len(r.done) == 0 {
		return c.Send("sent", sentMsg{})
	}
	slices.Sort(r.done)
	return c.Send("sent", sentMsg{Round: n, Lanes: r.done})
}

func (ls *laneSender) close() {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	for id, c := range ls.lanes {
		delete(ls.lanes, id)
		go c.Close()
	}
}

// laneReceiver takes chunks from the lanes of one session.
type laneReceiver struct {
	chunk func(*wire.Chunk) error // stores one chunk; safe for concurrent use

	mu    sync.Mutex
	cond  *sync.Cond
	round map[int]int // last round each open lane finished
	err   error       // a chunk could not be stored

	gate    sync.RWMutex // held for reading while a chunk is stored
	stopped bool
}

func newLaneReceiver(chunk func(*wire.Chunk) error) *laneReceiver {
	l := &laneReceiver{chunk: chunk, round: map[int]int{}}
	l.cond = sync.NewCond(&l.mu)
	return l
}

// join serves one authenticated lane until it ends.
func (l *laneReceiver) join(c *wire.Conn) {
	var m laneMsg
	f, err := c.Recv()
	if err != nil || f.Kind != "lane" || f.Decode(&m) != nil {
		return
	}
	l.mu.Lock()
	_, dup := l.round[m.ID]
	if dup || len(l.round) >= MaxLanes {
		l.mu.Unlock()
		return
	}
	l.round[m.ID] = 0
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.round, m.ID)
		l.cond.Broadcast()
		l.mu.Unlock()
	}()
	if c.Send("ready", struct{}{}) != nil {
		return
	}
	for {
		f, err := c.Recv()
		if err != nil {
			return
		}
		if f.Chunk != nil {
			if err := l.store(f.Chunk); err != nil {
				l.mu.Lock()
				l.err = err
				l.mu.Unlock()
				return
			}
			continue
		}
		var s sentMsg
		if f.Kind != "sent" || f.Decode(&s) != nil {
			return
		}
		l.mu.Lock()
		l.round[m.ID] = s.Round
		l.cond.Broadcast()
		l.mu.Unlock()
	}
}

func (l *laneReceiver) store(c *wire.Chunk) error {
	l.gate.RLock()
	defer l.gate.RUnlock()
	if l.stopped {
		return nil
	}
	return l.chunk(c)
}

// wait returns once every lane in s has finished the round or ended.
func (l *laneReceiver) wait(s sentMsg) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, id := range s.Lanes {
		for {
			if n, open := l.round[id]; !open || n >= s.Round {
				break
			}
			l.cond.Wait()
		}
	}
	return l.err
}

// stop makes lanes drop what still arrives (true) or store it again; when it
// returns, no chunk is being stored.
func (l *laneReceiver) stop(v bool) {
	l.gate.Lock()
	l.stopped = v
	l.gate.Unlock()
}
