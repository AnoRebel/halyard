// Package discovery finds peers: on the LAN with mDNS (this file's LAN
// type), and later through overlays and a rendezvous server. Discovery only
// suggests where a device might be; nothing it reports is trusted. The
// session handshake checks the device's key against the paired identity.
package discovery

import (
	"time"

	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Discovery sources.
const (
	SourceLAN       = "lan"
	SourceTailscale = "tailscale"
	SourceNetBird   = "netbird"
	SourceRemote    = "remote"
	SourceManual    = "manual"
)

// Peer is a device seen by a discovery source.
type Peer struct {
	// ID is the device ID the source claims (unverified until a handshake);
	// empty for overlay peers until a Halyard probe answers.
	ID string `json:"id,omitempty"`
	// Name is the source's name for the device (overlay host name).
	Name      string               `json:"name,omitempty"`
	Source    string               `json:"source"`
	Endpoints []transport.Endpoint `json:"endpoints"`
	// Caps lists advertised capabilities (e.g. protocol features).
	Caps []string  `json:"caps,omitempty"`
	Seen time.Time `json:"seen"`
}
