package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Probe timing: one attempt per endpoint, results reused for probeTTL.
const (
	probeTimeout = 3 * time.Second
	probeTTL     = time.Minute
)

// OverlaySource lists peers of an overlay network (discovery.Tailscale,
// discovery.NetBird).
type OverlaySource interface {
	Peers(ctx context.Context) ([]discovery.Peer, error)
}

type probeResult struct {
	id  string
	err error
	at  time.Time
}

// probeCache maps an endpoint to its last probe result.
// ponytail: unbounded map, fine for the peers of a few overlays; evict if
// sources ever list thousands of peers.
type probeCache struct {
	mu sync.Mutex
	m  map[string]probeResult
}

// prober is a transport that can open probe connections (transport.QUIC).
type prober interface {
	DialProbe(ctx context.Context, addr string) (net.Conn, error)
}

// Probe checks that a Halyard device answers at ep and returns its device
// ID, proven by a signed hello bound to the connection. Results (failures
// too) are cached for a minute.
func (e *Engine) Probe(ctx context.Context, ep transport.Endpoint) (string, error) {
	key := ep.String()
	e.probes.mu.Lock()
	r, ok := e.probes.m[key]
	e.probes.mu.Unlock()
	if ok && time.Since(r.at) < probeTTL {
		return r.id, r.err
	}
	id, err := e.probe(ctx, ep)
	if ctx.Err() != nil {
		return "", ctx.Err() // our own cancellation says nothing about the peer
	}
	e.probes.mu.Lock()
	if e.probes.m == nil {
		e.probes.m = map[string]probeResult{}
	}
	e.probes.m[key] = probeResult{id, err, time.Now()}
	e.probes.mu.Unlock()
	return id, err
}

func (e *Engine) probe(ctx context.Context, ep transport.Endpoint) (string, error) {
	tr, ok := e.reg.Get(ep.Transport)
	if !ok {
		return "", fmt.Errorf("unknown transport %q", ep.Transport)
	}
	p, ok := tr.(prober)
	if !ok {
		return "", fmt.Errorf("transport %q cannot probe", ep.Transport)
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	conn, err := p.DialProbe(ctx, ep.Addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(probeTimeout))
	if err := secure.SendProbeHello(conn, e.id); err != nil {
		return "", err
	}
	pub, err := secure.ReadHello(conn)
	if err != nil {
		return "", err
	}
	return identity.IDOf(pub), nil
}

// answerProbe reads the prober's hello and answers with this device's,
// unless the device is hidden and the prober is not paired with it.
func (e *Engine) answerProbe(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(probeTimeout))
	pub, err := secure.ReadProbeHello(conn)
	if err != nil || (!e.Visibility().Visible && !e.pairedKey(pub)) {
		return
	}
	secure.SendHello(conn, e.id)
}

// OverlayPeers lists the peers of the overlay sources that answer a Halyard
// probe, with their proven device IDs and only the endpoints that answered.
// A source that is not installed or not running is skipped.
func (e *Engine) OverlayPeers(ctx context.Context) ([]discovery.Peer, error) {
	return e.overlayPeers(ctx, func(string) bool { return true })
}

// overlayPeers probes only peers whose source want accepts.
func (e *Engine) overlayPeers(ctx context.Context, want func(source string) bool) ([]discovery.Peer, error) {
	var all []discovery.Peer
	for _, src := range e.sources() {
		ps, err := src.Peers(ctx)
		if errors.Is(err, discovery.ErrUnavailable) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			if want(p.Source) {
				all = append(all, p)
			}
		}
	}
	// Probe every endpoint at once; ids[i][j] is endpoint j of peer i.
	ids := make([][]string, len(all))
	var wg sync.WaitGroup
	for i, p := range all {
		ids[i] = make([]string, len(p.Endpoints))
		for j, ep := range p.Endpoints {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if id, err := e.Probe(ctx, ep); err == nil && id != e.id.ID() {
					ids[i][j] = id
				}
			}()
		}
	}
	wg.Wait()
	var out []discovery.Peer
	for i, p := range all {
		var eps []transport.Endpoint
		for j, ep := range p.Endpoints {
			if ids[i][j] != "" {
				p.ID, eps = ids[i][j], append(eps, ep)
			}
		}
		if len(eps) > 0 {
			p.Endpoints = eps
			out = append(out, p)
		}
	}
	return out, nil
}
