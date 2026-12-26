package engine

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/foldersync"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Folder sync runs on its own connection: session ID sync/1:<mode>:<pair
// id>, then the sync and commit messages and remote folder requests
// rooted at the pair's folder (core/pkg/foldersync). Only paired devices,
// and only the device the pair names.
const syncPrefix = "sync/1:"

func isSync(sid []byte) bool { return strings.HasPrefix(string(sid), syncPrefix) }

func syncSID(sid []byte) (secure.Mode, string, bool) {
	m, id, ok := strings.Cut(strings.TrimPrefix(string(sid), syncPrefix), ":")
	mode, err := secure.ParseMode(m)
	return mode, id, ok && err == nil && mode != secure.ModeNone && id != ""
}

// Syncs is the store of this device's sync pairs.
func (e *Engine) Syncs() *foldersync.Store { return e.syncs }

// SyncsChanged tells AutoSync that pairs were added, changed or removed.
func (e *Engine) SyncsChanged() {
	select {
	case e.syncKick <- struct{}{}:
	default:
	}
}

// claim marks a pair as running; false if it already is (either side).
func (e *Engine) claim(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.syncing[id] {
		return false
	}
	e.syncing[id] = true
	return true
}

func (e *Engine) release(id string) {
	e.mu.Lock()
	delete(e.syncing, id)
	e.mu.Unlock()
}

func (e *Engine) answerSync(ctx context.Context, conn net.Conn, tr transport.Transport, sid []byte, peer secure.Peer) {
	mode, id, ok := syncSID(sid)
	if !ok || mode.CheckPath(tr.Relay()) != nil {
		return
	}
	conn.SetDeadline(time.Time{})
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	var s *remotefs.Server
	p, err := e.syncs.Get(id)
	switch {
	case err != nil || p.Peer != peer.ID:
		s = refuse(remotefs.ErrDenied)
	case !e.claim(id):
		s = refuse(remotefs.ErrBusy)
	default:
		defer e.release(id)
		s = e.syncs.Server(p)
		s.Audit = func(op, _, path string, err error) {
			if op == "commit" && err == nil { // the other device ran it; in sync is in sync here too
				e.syncs.Update(id, func(q *foldersync.Pair) { q.Last = &foldersync.Result{At: time.Now().UTC()} })
			}
			if op == "sync" || op == "commit" {
				return
			}
			ev := events.Event{Kind: events.Audit, Peer: peer.ID, Path: tr.Name(), Op: op, Grant: id, File: path}
			if err != nil {
				ev.Error = err.Error()
			}
			e.events.Emit(ev)
		}
	}
	s.Serve(conn, mode, peer.PairKey, sid)
}

func refuse(err error) *remotefs.Server {
	return &remotefs.Server{
		Roots:  func() ([]remotefs.Root, error) { return nil, err },
		Open:   func(string, bool) (*remotefs.Dir, error) { return nil, err },
		Custom: func(string, json.RawMessage) (any, error) { return nil, err },
	}
}

// ErrUnreachable wraps a sync that couldn't connect: the pair is paused
// and retried.
var ErrUnreachable = errors.New("the other device can't be reached")

// SyncOptions for SyncNow.
type SyncOptions struct {
	DryRun bool   `json:"dry_run,omitempty"` // only report what would change
	Addr   string `json:"addr,omitempty"`    // pin the other device's address
}

// SyncNow runs pair id once with its device. The result is kept on the
// pair (not for a dry run).
func (e *Engine) SyncNow(ctx context.Context, id string, o SyncOptions) (foldersync.Result, error) {
	dryRun := o.DryRun
	p, err := e.syncs.Get(id)
	if err != nil {
		return foldersync.Result{}, err
	}
	res, err := e.syncOnce(ctx, p, o)
	if err != nil {
		res.Error = err.Error()
		res.Paused = errors.Is(err, ErrUnreachable)
	}
	if !dryRun && ctx.Err() == nil { // stopped (its pair changed, or the app closes): not a result
		e.syncs.Update(id, func(q *foldersync.Pair) { r := res; q.Last = &r })
		ev := events.Event{Kind: events.Synced, Peer: p.Peer, Grant: id, Bytes: res.Bytes}
		if err != nil {
			ev.Error = err.Error()
		}
		e.events.Emit(ev)
	}
	return res, err
}

func (e *Engine) syncOnce(ctx context.Context, p foldersync.Pair, o SyncOptions) (foldersync.Result, error) {
	dryRun := o.DryRun
	res := foldersync.Result{At: time.Now().UTC(), DryRun: dryRun}
	if !e.claim(p.ID) {
		return res, remotefs.ErrBusy
	}
	defer e.release(p.ID)
	peer, err := e.peers.Find(p.Peer)
	if err != nil {
		return res, err
	}
	sid := []byte(syncPrefix + string(secure.ModeE2E) + ":" + p.ID)
	conn, sp, err := e.dialPaired(ctx, peer, o.Addr, sid)
	if err != nil {
		return res, err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	c, err := remotefs.NewClient(conn, secure.ModeE2E, sp.PairKey, sid)
	if err != nil {
		return res, err
	}
	c.Params = p.Chunking
	name := peer.Name
	if name == "" {
		name = identity.Display(peer.ID)[:9]
	}
	res, err = e.syncs.Run(ctx, p, c, foldersync.Options{DryRun: dryRun,
		LocalName: identity.Display(e.id.ID())[:9], RemoteName: name})
	if err != nil && !remotefs.Coded(err) && ctx.Err() == nil && !errors.Is(err, foldersync.ErrPolicy) {
		err = errors.Join(ErrUnreachable, err) // dropped mid-run: retried
	}
	return res, err
}

// dialPaired opens an e2e connection to a paired device for sid: at addr,
// or where it was last seen on the LAN or an overlay, then its saved
// addresses. Failing to connect is ErrUnreachable.
func (e *Engine) dialPaired(ctx context.Context, peer peers.Peer, addr string, sid []byte) (net.Conn, secure.Peer, error) {
	addrs := []string{addr}
	if addr == "" {
		addrs = e.candidates(ctx, peer)
		if vs, err := e.Peers(ctx, PeersOptions{}); err == nil {
			for _, v := range vs {
				if v.ID == peer.ID {
					var found []string
					for _, ep := range v.Endpoints {
						found = append(found, ep.String())
					}
					addrs = append(found, addrs...)
				}
			}
		}
	}
	dctx, cancel := context.WithTimeout(ctx, DialTimeout*2)
	conn, _, _, err := e.dialAny(dctx, addrs, secure.ModeE2E)
	cancel()
	if err != nil {
		return nil, secure.Peer{}, errors.Join(ErrUnreachable, err)
	}
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	sp, err := secure.Initiate(conn, e.id, sid, peer.Key)
	if err != nil {
		conn.Close()
		return nil, secure.Peer{}, errors.Join(ErrUnreachable, err)
	}
	conn.SetDeadline(time.Time{})
	return conn, sp, nil
}

// AutoSyncOptions tunes AutoSync (zero values are the defaults).
type AutoSyncOptions struct {
	Watch foldersync.WatchOptions
	// Retry is the first wait after a failed run (default 15 s), doubling
	// up to MaxRetry (default 5 min).
	Retry, MaxRetry time.Duration
	// Reload re-reads the pairs this often (default 30 s), to start and
	// stop pairs added, turned on or off, or removed meanwhile.
	Reload time.Duration
	// Themes syncs custom themes this often (default 5 min), and soon
	// after ThemesChanged.
	Themes time.Duration
}

// AutoSync keeps every enabled pair in step until ctx ends: a run at
// start, after local changes, and, while the other device can't be
// reached (or is busy), retries with backoff, so a pair resumes on its
// own once the connection is back. The other device's own changes reach
// this one when that device runs.
func (e *Engine) AutoSync(ctx context.Context, o AutoSyncOptions) {
	if o.Retry <= 0 {
		o.Retry = 15 * time.Second
	}
	if o.MaxRetry <= 0 {
		o.MaxRetry = 5 * time.Minute
	}
	if o.Reload <= 0 {
		o.Reload = 30 * time.Second
	}
	if o.Themes <= 0 {
		o.Themes = 5 * time.Minute
	}
	type run struct {
		pair foldersync.Pair
		stop context.CancelFunc
		done chan struct{}
	}
	running := map[string]run{}
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Add(1)
	go func() { defer wg.Done(); e.themeLoop(ctx, o.Themes) }()
	tick := time.NewTicker(o.Reload)
	defer tick.Stop()
	for {
		ps, _ := e.syncs.List()
		want := map[string]foldersync.Pair{}
		for _, p := range ps {
			if p.Enabled {
				want[p.ID] = p
			}
		}
		for id, r := range running {
			if _, ok := want[id]; !ok {
				r.stop()
				delete(running, id)
			}
		}
		for id, p := range want {
			old, ok := running[id]
			if ok && samePlace(old.pair, p) {
				continue
			}
			if ok {
				old.stop() // what to sync changed: start over with that
			}
			pctx, stop := context.WithCancel(ctx)
			r := run{p, stop, make(chan struct{})}
			running[id] = r
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer close(r.done)
				if ok {
					<-old.done
				}
				e.keepInStep(pctx, p, o)
			}()
		}
		select {
		case <-ctx.Done():
			for _, r := range running {
				r.stop()
			}
			return
		case <-tick.C:
		case <-e.syncKick:
		}
	}
}

// samePlace: both sync the same files with the same device.
func samePlace(p, q foldersync.Pair) bool {
	return p.Peer == q.Peer && p.Root == q.Root && slices.Equal(p.Skip, q.Skip) && slices.Equal(p.Include, q.Include) && slices.Equal(p.Exclude, q.Exclude)
}

func (e *Engine) keepInStep(ctx context.Context, p foldersync.Pair, o AutoSyncOptions) {
	kick := make(chan struct{}, 1)
	trigger := func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	go e.syncs.Watch(ctx, p, o.Watch, trigger)
	trigger() // catch up on whatever changed while not running
	wait := o.Retry
	var retry <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-kick:
		case <-retry:
		}
		retry = nil
		_, err := e.SyncNow(ctx, p.ID, SyncOptions{})
		switch {
		case err == nil:
			wait = o.Retry
		case ctx.Err() != nil:
			return
		case errors.Is(err, ErrUnreachable), errors.Is(err, remotefs.ErrBusy):
			jitter := time.Duration(rand.Int64N(int64(wait)/4 + 1))
			retry = time.After(wait + jitter)
			wait = min(wait*2, o.MaxRetry)
		}
		// Other failures (policies disagree, no pair there) wait for the
		// next local change: retrying wouldn't help.
	}
}
