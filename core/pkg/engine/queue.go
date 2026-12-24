package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
)

// Transfer priorities (SendRequest.Priority, SessionInfo.Priority).
const (
	PriorityHigh   = "high"
	PriorityNormal = "normal"
	PriorityLow    = "low"
)

func priorityRank(p string) int {
	switch p {
	case PriorityHigh:
		return 1
	case PriorityLow:
		return -1
	}
	return 0
}

func validPriority(p string) error {
	switch p {
	case PriorityHigh, PriorityNormal, PriorityLow:
		return nil
	}
	return fmt.Errorf("unknown priority %q (use high, normal or low)", p)
}

// TransferLimits is how many transfers run at once; the rest wait their
// turn (StateQueued). 0 means no limit. Text doesn't count.
type TransferLimits struct {
	Sends    int `json:"sends"`
	Receives int `json:"receives"`
}

const (
	defaultLimit = 3
	limitsFile   = "limits.json"
	queueFile    = "queue.json" // in a send's outbox: its priority
	// minRun is how long a send runs at least before one of a higher
	// priority interrupts it: reconnecting costs time too.
	minRun = 10 * time.Second
	// maxHeld bounds the connections held by receives waiting their turn.
	maxHeld = 20
	// maxFinished is how many finished sessions are listed.
	maxFinished = 500
)

// place is a session's position in the queue; e.mu guards it.
type place struct {
	rank    int
	order   int64         // arrival; MoveToTop makes it the lowest
	waiting chan struct{} // closed when its turn comes; nil otherwise
	running bool          // takes one of the limited places
	since   time.Time     // running since
	stop    func()        // ends the current run (interrupting); nil if it can't be
	stopped bool          // stop was called
}

// TransferLimits returns the saved limits.
func (e *Engine) TransferLimits() TransferLimits {
	l := TransferLimits{defaultLimit, defaultLimit}
	if b, err := os.ReadFile(filepath.Join(e.cfg.StateDir, limitsFile)); err == nil {
		json.Unmarshal(b, &l)
	}
	return l
}

// SetTransferLimits saves l and starts what now has room. Running transfers
// are not stopped.
func (e *Engine) SetTransferLimits(l TransferLimits) error {
	if l.Sends < 0 || l.Receives < 0 {
		return fmt.Errorf("a limit can't be negative (0 means no limit)")
	}
	b, _ := json.Marshal(l)
	if err := os.WriteFile(filepath.Join(e.cfg.StateDir, limitsFile), b, 0o600); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.limits = l
	e.schedule()
	return nil
}

// SetPriority changes a session's priority, whether it waits or runs.
func (e *Engine) SetPriority(sid, priority string) error {
	if err := validPriority(priority); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[sid]
	if s == nil && !e.savePriority(sid, priority) {
		return fmt.Errorf("no session %s", sid)
	}
	if s != nil {
		if s.info.Direction == "send" {
			e.savePriority(sid, priority)
		}
		s.info.Priority, s.place.rank = priority, priorityRank(priority)
		e.schedule()
	}
	return nil
}

// savePriority keeps an unfinished send's priority for Resume; it reports
// whether there is such a send.
func (e *Engine) savePriority(sid, priority string) bool {
	if _, err := os.Stat(transfer.OutboxFile(e.cfg.StateDir, sid, "targets.json")); err != nil {
		return false
	}
	b, _ := json.Marshal(map[string]string{"priority": priority})
	return os.WriteFile(transfer.OutboxFile(e.cfg.StateDir, sid, queueFile), b, 0o600) == nil
}

func (e *Engine) savedPriority(sid string) string {
	var q struct{ Priority string }
	if b, err := os.ReadFile(transfer.OutboxFile(e.cfg.StateDir, sid, queueFile)); err == nil {
		json.Unmarshal(b, &q)
	}
	if validPriority(q.Priority) != nil {
		return PriorityNormal
	}
	return q.Priority
}

// MoveToTop makes a waiting session the next of its priority.
func (e *Engine) MoveToTop(sid string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[sid]
	if s == nil || s.place.waiting == nil {
		return fmt.Errorf("session %s is not waiting for its turn", sid)
	}
	for _, o := range e.sessions {
		s.place.order = min(s.place.order, o.place.order-1)
	}
	e.schedule()
	return nil
}

// enter waits for s's turn and reports whether it came before ctx ended.
// stop, if set, may be called to interrupt the run for a higher priority;
// the caller then calls leave and enter again.
func (e *Engine) enter(ctx context.Context, s *session, stop func()) bool {
	turn := make(chan struct{})
	e.mu.Lock()
	s.place.waiting, s.place.stop, s.place.stopped = turn, stop, false
	e.schedule()
	queued := s.place.waiting != nil
	if queued {
		s.setState(StateQueued)
	}
	ev := events.Event{Kind: events.Queued, Session: s.info.ID, Direction: s.info.Direction, TotalBytes: s.info.TotalBytes}
	e.mu.Unlock()
	if queued {
		e.raw.Emit(ev)
	}
	select {
	case <-turn:
	case <-ctx.Done():
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if ctx.Err() != nil {
		s.place.waiting, s.place.running = nil, false
		e.schedule()
		return false
	}
	if queued {
		s.setState(StateRunning)
	}
	s.info.Interrupted = false
	return true
}

// leave gives s's place to the next one; it reports whether the run was
// interrupted for a higher priority.
func (e *Engine) leave(s *session) (interrupted bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s.place.running = false
	interrupted = s.place.stopped
	e.schedule()
	return interrupted
}

// setState sets the session's state and that of its unfinished peers.
// Callers hold e.mu.
func (s *session) setState(state string) {
	s.info.State = state
	for i := range s.info.Peers {
		if p := &s.info.Peers[i]; active(p.State) {
			p.State = state
			if state == StateQueued {
				s.stopRate(p)
			}
		}
	}
}

// active reports whether a session in this state still has a goroutine.
func active(state string) bool {
	switch state {
	case StateRunning, StateQueued, StateAsking, StateWaiting, StateHeld:
		return true
	}
	return false
}

// idle reports whether s only waits for other devices: it takes no place, so
// devices that are away don't hold up the rest. Once one is back the
// transfer goes on at once, even past the limit.
func (s *session) idle() bool {
	for _, p := range s.info.Peers {
		if p.State == StateRunning || p.State == StateQueued {
			return false
		}
	}
	return true
}

// schedule starts waiting sessions while there is room, and interrupts sends
// of a lower priority when there is none. Callers hold e.mu.
func (e *Engine) schedule() {
	for dir, limit := range map[string]int{"send": e.limits.Sends, "receive": e.limits.Receives} {
		var waiting, running []*session
		stopping := 0
		for _, s := range e.sessions {
			switch p := &s.place; {
			case s.info.Direction != dir:
			case p.waiting != nil:
				waiting = append(waiting, s)
			case p.running && p.stopped:
				stopping++ // its place is given away already
			case p.running && !s.idle():
				running = append(running, s)
			}
		}
		slices.SortFunc(waiting, func(a, b *session) int {
			return cmp.Or(cmp.Compare(b.place.rank, a.place.rank), cmp.Compare(a.place.order, b.place.order))
		})
		// The first to interrupt: the lowest priority, then the last started.
		slices.SortFunc(running, func(a, b *session) int {
			return cmp.Or(cmp.Compare(a.place.rank, b.place.rank), b.place.since.Compare(a.place.since))
		})
		n := len(running) + stopping
		for _, s := range waiting {
			if limit == 0 || n < limit {
				n++
				close(s.place.waiting)
				s.place.waiting, s.place.running, s.place.since = nil, true, time.Now()
				continue
			}
			if stopping > 0 {
				stopping-- // s gets that place
				continue
			}
			if len(running) == 0 || running[0].place.stop == nil || running[0].place.rank >= s.place.rank {
				break
			}
			v := running[0]
			if ran := time.Since(v.place.since); ran < e.minRun {
				time.AfterFunc(e.minRun-ran, func() {
					e.mu.Lock()
					defer e.mu.Unlock()
					e.schedule()
				})
				break
			}
			running = running[1:]
			v.place.stopped = true
			v.info.Interrupted = true
			v.place.stop()
		}
	}
}

// held counts receives waiting their turn. Callers hold e.mu.
func (e *Engine) held() (n int) {
	for _, s := range e.sessions {
		if s.info.Direction == "receive" && s.place.waiting != nil {
			n++
		}
	}
	return n
}

// Forget removes finished sessions from the list: the given ones, or every
// completed or declined one. Received files stay. A partial transfer is only
// removed by its ID, as the files left out can't be asked for any more then.
func (e *Engine) Forget(sids ...string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range sids {
		s := e.sessions[id]
		if s == nil || s.info.State == StatePartial {
			if e.forgetPartial(id) || s != nil {
				delete(e.sessions, id)
				continue
			}
			return fmt.Errorf("no session %s", id)
		}
		if s.info.State != StateCompleted && s.info.State != StateDeclined {
			return fmt.Errorf("session %s isn't finished; cancel it instead", id)
		}
		delete(e.sessions, id)
	}
	if len(sids) == 0 {
		e.forgetFinished(0)
	}
	return nil
}

// forgetFinished drops the oldest completed or declined sessions beyond
// keep. Callers hold e.mu.
func (e *Engine) forgetFinished(keep int) {
	var done []*session
	for _, s := range e.sessions {
		if s.info.State == StateCompleted || s.info.State == StateDeclined {
			done = append(done, s)
		}
	}
	slices.SortFunc(done, func(a, b *session) int { return b.started.Compare(a.started) })
	for _, s := range done[min(keep, len(done)):] {
		delete(e.sessions, s.info.ID)
	}
}
