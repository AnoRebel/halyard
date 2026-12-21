package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Connection names beyond the discovery sources (lan, tailscale, netbird,
// manual): hole-punched QUIC and the relay, when a server is configured.
const (
	ConnPunched = "punched"
	ConnRelay   = rendezvous.TransportRelay
)

// measureTTL is how long a measurement is shown before it counts as stale.
const measureTTL = 5 * time.Minute

// Connection is one way to reach a paired peer, with its latest measurement
// (under measureTTL old) if any.
type Connection struct {
	Name        string               `json:"name"`
	Endpoints   []transport.Endpoint `json:"endpoints"`
	Measurement *Measurement         `json:"measurement,omitempty"`
	// Error is why the latest test of this connection failed, if it did.
	Error string `json:"error,omitempty"`
}

// ConnectionResult is one connection's outcome in Measure.
type ConnectionResult struct {
	Connection  string       `json:"connection"`
	Measurement *Measurement `json:"measurement,omitempty"`
	Error       string       `json:"error,omitempty"`
}

// PeerConnections is a listed device with its connections (paired
// devices only).
type PeerConnections struct {
	PeerView
	Connections []Connection `json:"connections,omitempty"`
}

// WithConnections lists v's connections if it is paired and measures
// them: all, or only the one named connection, with latency when latency
// is set and a speed burst too when speed is set. Unmeasured connections
// show their cached result, if any.
func (e *Engine) WithConnections(ctx context.Context, v PeerView, connection string, latency, speed bool) (PeerConnections, error) {
	o := PeerConnections{PeerView: v}
	if !v.Paired {
		return o, nil
	}
	o.Connections = e.ConnectionsOf(v)
	cs := o.Connections
	if connection != "" {
		i := slices.IndexFunc(cs, func(c Connection) bool { return c.Name == connection })
		if i < 0 {
			return o, fmt.Errorf("%s has no %s connection (it has: %s)", orID(v), connection, connectionNames(cs))
		}
		cs = cs[i : i+1]
	}
	if latency || speed {
		for _, r := range e.MeasureConnections(ctx, v.ID, cs, speed) {
			i := slices.IndexFunc(o.Connections, func(c Connection) bool { return c.Name == r.Connection })
			o.Connections[i].Measurement, o.Connections[i].Error = r.Measurement, r.Error
		}
	}
	return o, nil
}

func orID(v PeerView) string {
	if v.Name != "" {
		return v.Name
	}
	return v.ID
}

// measureCache keeps measurements by peer ID and connection name. A
// latency-only result keeps the speed of an earlier test, which expires on
// its own clock (speedAt), so listing devices never forgets a speed test.
// ponytail: unbounded map, a few entries per paired peer.
type measureCache struct {
	mu sync.Mutex
	m  map[string]cached
}

type cached struct {
	m       Measurement
	speedAt time.Time
}

func (c *measureCache) get(key string) *Measurement {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || time.Since(e.m.At) >= measureTTL {
		return nil
	}
	m := e.m
	if time.Since(e.speedAt) >= measureTTL {
		m.Bytes, m.Ms, m.BytesPerS = 0, 0, 0
	}
	return &m
}

func (c *measureCache) put(key string, m Measurement) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]cached{}
	}
	e := cached{m: m, speedAt: m.At}
	if old, ok := c.m[key]; ok && m.BytesPerS == 0 && old.m.BytesPerS > 0 {
		e.m.Bytes, e.m.Ms, e.m.BytesPerS, e.speedAt = old.m.Bytes, old.m.Ms, old.m.BytesPerS, old.speedAt
	}
	c.m[key] = e
}

// Connections lists the ways to reach the paired peer ref: one per
// discovery source that found it (and its saved addresses, as manual), then
// punched and relay when those transports are set up.
func (e *Engine) Connections(ctx context.Context, ref string) ([]Connection, error) {
	p, err := e.peers.Find(ref)
	if err != nil {
		return nil, err
	}
	views, err := e.Peers(ctx, PeersOptions{})
	if err != nil {
		return nil, err
	}
	v := PeerView{ID: p.ID}
	if i := slices.IndexFunc(views, func(v PeerView) bool { return v.ID == p.ID }); i >= 0 {
		v = views[i]
	}
	return e.ConnectionsOf(v), nil
}

// ConnectionsOf is Connections for a view Peers already returned (no
// second discovery).
func (e *Engine) ConnectionsOf(v PeerView) []Connection {
	var cs []Connection
	for _, src := range v.Sources {
		cs = append(cs, Connection{Name: src, Endpoints: v.bySource[src]})
	}
	for _, t := range e.reg.Transports() {
		d, ok := t.(transport.ByDevice)
		if !ok || !d.ByDevice() || t.Name() == rendezvous.TransportWebRTC {
			continue // webrtc is for browser peers
		}
		name := t.Name()
		if name == rendezvous.TransportPunch {
			name = ConnPunched
		}
		cs = append(cs, Connection{Name: name, Endpoints: []transport.Endpoint{{Transport: t.Name(), Addr: v.ID}}})
	}
	for i := range cs {
		cs[i].Measurement = e.measured.get(v.ID + "/" + cs[i].Name)
	}
	return cs
}

// Measure tests the paired peer ref over one connection, or every
// connection when connection is "": latency for all of them at once, then,
// when speed is set, a speed burst on each in turn (they would share the
// link otherwise). Results are kept for Connections.
func (e *Engine) Measure(ctx context.Context, ref, connection string, speed bool) ([]ConnectionResult, error) {
	p, err := e.peers.Find(ref)
	if err != nil {
		return nil, err
	}
	cs, err := e.Connections(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if connection != "" {
		i := slices.IndexFunc(cs, func(c Connection) bool { return c.Name == connection })
		if i < 0 {
			return nil, fmt.Errorf("%s has no %s connection (it has: %s)", ref, connection, connectionNames(cs))
		}
		cs = cs[i : i+1]
	}
	if len(cs) == 0 {
		return nil, fmt.Errorf("no connection to %s found", ref)
	}
	return e.MeasureConnections(ctx, p.ID, cs, speed), nil
}

// MeasureConnections is Measure over connections already listed for the
// paired peer peerID.
func (e *Engine) MeasureConnections(ctx context.Context, peerID string, cs []Connection, speed bool) []ConnectionResult {
	out := make([]ConnectionResult, len(cs))
	measured := make([]*Measurement, len(cs)) // this run's own result per connection, for history
	run := func(i int, speed bool) {
		m, err := e.measureConnection(ctx, peerID, cs[i], speed)
		out[i] = ConnectionResult{Connection: cs[i].Name}
		if err != nil {
			out[i].Error = err.Error() // history keeps the latency found before a failed speed burst
			return
		}
		measured[i] = &m
		// The cached result: a latency-only test keeps an earlier speed.
		e.measured.put(peerID+"/"+cs[i].Name, m)
		out[i].Measurement = e.measured.get(peerID + "/" + cs[i].Name)
	}
	if !speed || len(cs) > 1 {
		var wg sync.WaitGroup
		for i := range cs {
			wg.Go(func() { run(i, false) })
		}
		wg.Wait()
	}
	if speed {
		for i := range cs {
			if out[i].Error == "" { // unreachable connections were found above
				run(i, true)
			}
		}
	}
	// One history entry per connection tested: the speed run's when there was one.
	for i, m := range measured {
		if m != nil {
			_ = e.hist.add(peerID, HistoryEntry{At: m.At, Connection: cs[i].Name, LatencyMs: m.LatencyMs, BytesPerS: m.BytesPerS}) // best effort: a full disk doesn't fail a test
		}
	}
	return out
}

// measureConnection tests c over its endpoints in turn; the first that
// answers is used. A refusal is final (the peer answered).
func (e *Engine) measureConnection(ctx context.Context, peerID string, c Connection, speed bool) (Measurement, error) {
	err := errors.New("no endpoint")
	for _, ep := range c.Endpoints {
		var m Measurement
		if m, err = e.measureAddr(ctx, peerID, ep.String(), c.Name, speed); err == nil {
			return m, nil
		}
		if _, refused := errors.AsType[*RefusedError](err); refused || ctx.Err() != nil {
			return m, err
		}
	}
	return Measurement{}, err
}

// viaAddrs resolves a target's Via: the endpoints of that one connection.
func (e *Engine) viaAddrs(ctx context.Context, peerID string, t Target, mode secure.Mode) ([]string, error) {
	if t.Addr != "" || t.Source != "" || strings.HasPrefix(t.Peer, "@") {
		return nil, errors.New("via can't be combined with an address, a source or a group")
	}
	if t.Via == ConnRelay {
		if err := mode.CheckPath(true); err != nil {
			return nil, err
		}
	}
	cs, err := e.Connections(ctx, peerID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(cs, func(c Connection) bool { return c.Name == t.Via })
	if i < 0 {
		return nil, fmt.Errorf("%s has no %s connection (it has: %s)", t.Peer, t.Via, connectionNames(cs))
	}
	var addrs []string
	for _, ep := range cs[i].Endpoints {
		addrs = append(addrs, ep.String())
	}
	return addrs, nil
}

func connectionNames(cs []Connection) string {
	var ns []string
	for _, c := range cs {
		ns = append(ns, c.Name)
	}
	if len(ns) == 0 {
		return "none"
	}
	return strings.Join(ns, ", ")
}
