package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// TransportNetBird names endpoints on NetBird addresses (QUIC over the
// NetBird interface, routed by the OS).
const TransportNetBird = "netbird"

// NetBird lists peers from `netbird status --json`. It works the same with
// NetBird's cloud and with a self-hosted management server, and does not
// import the netbirdio/netbird module.
type NetBird struct {
	Run  Runner // default Exec
	Port int    // Halyard port on peers; default DefaultPort
}

type nbStatus struct {
	DaemonStatus string
	Peers        struct {
		Details []*nbPeer
	}
}

type nbPeer struct {
	FQDN        string
	NetbirdIP   string
	NetbirdIPv6 string
	Status      string
}

// Peers returns the peers the NetBird client knows. With lazy connections
// (the default in recent NetBird) most peers are "Idle" until traffic starts,
// so all peers are listed and the Halyard probe decides reachability. It
// fails with ErrUnavailable when NetBird is not installed or not connected.
func (n NetBird) Peers(ctx context.Context) ([]Peer, error) {
	run, port := n.Run, n.Port
	if run == nil {
		run = Exec
	}
	if port == 0 {
		port = DefaultPort
	}
	out, err := run(ctx, "netbird", "status", "--json")
	if err != nil {
		return nil, err
	}
	var st nbStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, fmt.Errorf("%w: unreadable netbird status: %v", ErrUnavailable, err)
	}
	if st.DaemonStatus != "Connected" {
		return nil, fmt.Errorf("%w: netbird is %s", ErrUnavailable, strings.ToLower(orUnknown(st.DaemonStatus)))
	}
	now := time.Now()
	var peers []Peer
	for _, p := range st.Peers.Details {
		if p == nil {
			continue
		}
		eps := overlayEndpoints(TransportNetBird, []string{p.NetbirdIP, p.NetbirdIPv6}, port)
		if len(eps) == 0 {
			continue
		}
		peers = append(peers, Peer{Name: hostLabel(p.FQDN), Source: SourceNetBird, Endpoints: eps, Seen: now})
	}
	slices.SortFunc(peers, func(a, b Peer) int { return strings.Compare(a.Name, b.Name) })
	return peers, nil
}
