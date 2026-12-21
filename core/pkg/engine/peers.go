package engine

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// DefaultLANWait is how long Peers browses mDNS.
const DefaultLANWait = 2 * time.Second

// PeerView is a device this one knows: paired, discovered, or both.
type PeerView struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Paired bool   `json:"paired"`
	// Sources says where the device was found: lan, tailscale, netbird, and
	// manual for addresses saved with a paired peer.
	Sources   []string             `json:"sources"`
	Endpoints []transport.Endpoint `json:"endpoints,omitempty"`
	// bySource keeps each source's own endpoints, for Connections.
	bySource map[string][]transport.Endpoint
}

// PeersOptions selects what Peers looks at.
type PeersOptions struct {
	// Sources limits discovery to these sources (default: all). Paired peers
	// not found on them are left out.
	Sources []string `json:"sources,omitempty"`
	// LANWait is how long to browse mDNS (default DefaultLANWait).
	LANWait time.Duration `json:"-"`
}

func (o PeersOptions) want(source string) bool {
	return len(o.Sources) == 0 || slices.Contains(o.Sources, source)
}

// KnownSources are the values PeersOptions.Sources and Target.Source accept.
var KnownSources = []string{discovery.SourceLAN, discovery.SourceTailscale, discovery.SourceNetBird, discovery.SourceManual}

// Peers lists paired peers and discovered devices, merged by device ID, with
// every source each was found on. Overlay devices are listed only if they
// answer a probe (see OverlayPeers).
func (e *Engine) Peers(ctx context.Context, o PeersOptions) ([]PeerView, error) {
	for _, s := range o.Sources {
		if !slices.Contains(KnownSources, s) {
			return nil, fmt.Errorf("unknown source %q (use %s)", s, strings.Join(KnownSources, ", "))
		}
	}
	byID := map[string]*PeerView{}
	view := func(id string) *PeerView {
		v := byID[id]
		if v == nil {
			v = &PeerView{ID: id, Sources: []string{}}
			byID[id] = v
		}
		return v
	}
	add := func(p discovery.Peer) {
		if p.ID == "" || p.ID == e.id.ID() {
			return
		}
		v := view(p.ID)
		if v.Name == "" {
			v.Name = p.Name
		}
		if !slices.Contains(v.Sources, p.Source) {
			v.Sources = append(v.Sources, p.Source)
		}
		for _, ep := range p.Endpoints {
			if !slices.Contains(v.Endpoints, ep) {
				v.Endpoints = append(v.Endpoints, ep)
			}
			if v.bySource == nil {
				v.bySource = map[string][]transport.Endpoint{}
			}
			if !slices.Contains(v.bySource[p.Source], ep) {
				v.bySource[p.Source] = append(v.bySource[p.Source], ep)
			}
		}
	}

	paired, err := e.peers.List()
	if err != nil {
		return nil, err
	}
	for _, p := range paired {
		v := view(p.ID)
		v.Name, v.Paired = p.Name, true
	}
	if o.want(discovery.SourceManual) {
		for _, p := range paired {
			var eps []transport.Endpoint
			for _, a := range p.Addrs {
				eps = append(eps, e.Endpoint(a))
			}
			if len(eps) > 0 {
				add(discovery.Peer{ID: p.ID, Source: discovery.SourceManual, Endpoints: eps})
			}
		}
	}
	if o.want(discovery.SourceLAN) {
		wait := o.LANWait
		if wait == 0 {
			wait = DefaultLANWait
		}
		var lan discovery.LAN
		bctx, cancel := context.WithTimeout(ctx, wait)
		lan.Browse(bctx) // no multicast interface: nothing found, like any empty LAN
		cancel()
		for _, p := range lan.Peers() {
			add(p)
		}
	}
	ops, err := e.overlayPeers(ctx, o.want)
	if err != nil {
		return nil, err
	}
	for _, p := range ops {
		add(p)
	}

	var out []PeerView
	for _, v := range byID {
		if len(o.Sources) > 0 && len(v.Sources) == 0 {
			continue // paired, but not found on the requested sources
		}
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b PeerView) int {
		if a.Paired != b.Paired {
			if a.Paired {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name+a.ID, b.Name+b.ID)
	})
	return out, nil
}

// resolveTargets expands groups ("@tailscale": every paired peer found on
// that source) and fills in the address of targets that name a source.
func (e *Engine) resolveTargets(ctx context.Context, ts []Target) ([]Target, error) {
	var out []Target
	views := map[string][]PeerView{}
	lookup := func(src string) ([]PeerView, error) {
		if v, ok := views[src]; ok {
			return v, nil
		}
		v, err := e.Peers(ctx, PeersOptions{Sources: []string{src}})
		views[src] = v
		return v, err
	}
	for _, t := range ts {
		if src, ok := strings.CutPrefix(t.Peer, "@"); ok {
			vs, err := lookup(src)
			if err != nil {
				return nil, err
			}
			n := 0
			for _, v := range vs {
				if v.Paired && len(v.Endpoints) > 0 {
					out = append(out, Target{Peer: v.ID, Addr: v.Endpoints[0].String()})
					n++
				}
			}
			if n == 0 {
				return nil, fmt.Errorf("no paired peer found on %s", src)
			}
			continue
		}
		if t.Addr == "" && t.Source != "" {
			p, err := e.peers.Find(t.Peer)
			if err != nil {
				return nil, err
			}
			vs, err := lookup(t.Source)
			if err != nil {
				return nil, err
			}
			i := slices.IndexFunc(vs, func(v PeerView) bool { return v.ID == p.ID })
			if i < 0 || len(vs[i].Endpoints) == 0 {
				return nil, fmt.Errorf("%s was not found on %s", t.Peer, t.Source)
			}
			t.Addr = vs[i].Endpoints[0].String()
		}
		out = append(out, t)
	}
	return out, nil
}

// Announce advertises ln on the LAN with mDNS until stop is called, if ln is
// a lan listener reachable from the network (not bound to loopback);
// otherwise it does nothing.
func (e *Engine) Announce(ln *Listener) (stop func(), err error) {
	ua, ok := ln.Addr().(*net.UDPAddr)
	if ln.Transport.Name() != discovery.TransportLAN || !ok || ua.IP.IsLoopback() {
		return func() {}, nil
	}
	var lan discovery.LAN
	return lan.Announce(discovery.Announcement{DeviceID: e.id.ID(), Port: ua.Port})
}
