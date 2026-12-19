package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// TransportTailscale names endpoints on Tailscale addresses (QUIC over the
// tailnet; the OS routes 100.x / fd7a: addresses through the tunnel).
const TransportTailscale = "tailscale"

// Tailscale lists tailnet peers from `tailscale status --json`. It works the
// same with Tailscale's servers and with Headscale.
type Tailscale struct {
	Run  Runner // default Exec
	Port int    // Halyard port on peers; default DefaultPort
}

type tsStatus struct {
	BackendState string
	Peer         map[string]*tsPeer
}

type tsPeer struct {
	HostName     string
	DNSName      string
	OS           string
	TailscaleIPs []string
	Online       bool
}

// Peers returns online tailnet peers. Entries without a usable address are
// skipped. It fails with ErrUnavailable when Tailscale is not installed or
// not running.
func (t Tailscale) Peers(ctx context.Context) ([]Peer, error) {
	run, port := t.Run, t.Port
	if run == nil {
		run = Exec
	}
	if port == 0 {
		port = DefaultPort
	}
	out, err := run(ctx, tailscaleCLI(), "status", "--json")
	if err != nil {
		return nil, err
	}
	var st tsStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, fmt.Errorf("%w: unreadable tailscale status: %v", ErrUnavailable, err)
	}
	if st.BackendState != "Running" {
		return nil, fmt.Errorf("%w: tailscale is %s", ErrUnavailable, strings.ToLower(orUnknown(st.BackendState)))
	}
	now := time.Now()
	var peers []Peer
	for _, p := range st.Peer {
		if p == nil || !p.Online {
			continue
		}
		var eps []transport.Endpoint
		for _, s := range p.TailscaleIPs {
			ip, err := netip.ParseAddr(s)
			if err != nil {
				continue
			}
			eps = append(eps, transport.Endpoint{Transport: TransportTailscale, Addr: net.JoinHostPort(ip.String(), strconv.Itoa(port))})
		}
		if len(eps) == 0 {
			continue
		}
		name := p.HostName
		if dns, _, ok := strings.Cut(p.DNSName, "."); ok && dns != "" {
			name = dns // unique within the tailnet, unlike HostName
		}
		peers = append(peers, Peer{Name: name, Source: SourceTailscale, Endpoints: eps, Seen: now})
	}
	slices.SortFunc(peers, func(a, b Peer) int { return strings.Compare(a.Name, b.Name) })
	return peers, nil
}

func orUnknown(s string) string {
	if s == "" {
		return "in an unknown state"
	}
	return s
}

// macAppCLI is the CLI inside the Tailscale app from the Mac App Store or
// tailscale.com, which does not put `tailscale` on PATH.
const macAppCLI = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"

func tailscaleCLI() string {
	if _, err := exec.LookPath("tailscale"); err != nil && runtime.GOOS == "darwin" {
		if _, err := os.Stat(macAppCLI); err == nil {
			return macAppCLI
		}
	}
	return "tailscale"
}
