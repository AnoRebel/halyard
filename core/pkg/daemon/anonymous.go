package daemon

import (
	"context"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/peers"
)

// Anonymous engines (engine.NewAnonymous) run code transfers and link drops
// the client asked to make anonymously. Their sessions, requests and events
// appear in the API beside the main engine's; each is closed, with all it
// kept, once it has been idle for a while.
const (
	anonWait   = 30 * time.Minute // for the other side to send, after a code
	anonLinger = 10 * time.Minute // a finished session stays listed this long
)

type anons struct {
	mu  sync.Mutex
	set map[*engine.Engine]func() // engine → stop forwarding its events
	bus events.Bus                // their events, for GET /v1/events
}

// engines returns main and the anonymous engines.
func (a *anons) engines(main *engine.Engine) []*engine.Engine {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []*engine.Engine{main}
	for e := range a.set {
		out = append(out, e)
	}
	return out
}

// add starts tracking ae: its events go to the API's stream, and it is
// closed when nothing has happened for a while and no session runs (cancel
// is called then too).
func (a *anons) add(ae *engine.Engine, cancel context.CancelFunc) {
	ch, stop := ae.Events(256)
	a.mu.Lock()
	if a.set == nil {
		a.set = map[*engine.Engine]func(){}
	}
	a.set[ae] = stop
	a.mu.Unlock()
	go func() {
		t := time.NewTimer(anonWait)
		defer t.Stop()
		for {
			select {
			case ev, ok := <-ch:
				if !ok {
					return
				}
				a.bus.Emit(ev)
				t.Reset(anonWait)
				if ev.Kind == events.Completed || ev.Kind == events.Failed || ev.Kind == events.Declined || ev.Kind == events.Canceled {
					t.Reset(anonLinger)
				}
			case <-t.C:
				if running(ae) {
					t.Reset(anonLinger)
					continue
				}
				cancel()
				a.remove(ae)
				return
			}
		}
	}()
}

func running(e *engine.Engine) bool {
	for _, s := range e.Sessions() {
		if s.State == engine.StateRunning {
			return true
		}
	}
	return len(e.Requests()) > 0
}

func (a *anons) remove(ae *engine.Engine) {
	a.mu.Lock()
	stop, ok := a.set[ae]
	delete(a.set, ae)
	a.mu.Unlock()
	if ok {
		stop()
		ae.Close()
	}
}

// closeAll closes every anonymous engine (the daemon stops).
func (a *anons) closeAll() {
	a.mu.Lock()
	all := a.set
	a.set = nil
	a.mu.Unlock()
	for ae, stop := range all {
		stop()
		ae.Close()
	}
}

// joinAnonymous uses a one-shot code on a new anonymous engine, which then
// receives what the other device sends (asking first, as code transfers
// always do) until it is idle.
func joinAnonymous(ctx context.Context, an *anons, e *engine.Engine, code string) (peers.Peer, error) {
	if e.ServerURL() == "" {
		return peers.Peer{}, engine.ErrCodeNeedsServer
	}
	ae, err := e.NewAnonymous(ctx)
	if err != nil {
		return peers.Peer{}, err
	}
	rctx, cancel := context.WithCancel(context.Background())
	lns, err := ae.ServerListeners(rctx)
	if err == nil {
		var p peers.Peer
		if p, err = ae.JoinCode(ctx, code); err == nil {
			go ae.ReceiveOn(rctx, lns, engine.ReceiveOptions{UseSettings: true, Collision: journal.CollisionRename})
			an.add(ae, cancel)
			return p, nil
		}
	}
	cancel()
	ae.Close()
	return peers.Peer{}, err
}
