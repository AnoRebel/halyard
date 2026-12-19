package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// DefaultPort is where Halyard listens on overlay addresses (the probe
// confirms it).
const DefaultPort = 47474

// ErrUnavailable means a discovery source is not installed, not running, or
// not connected. Other sources keep working.
var ErrUnavailable = errors.New("discovery source unavailable")

// Runner runs a command and returns its standard output. Overlay adapters
// read their client's status through it; tests replace it with recorded
// output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec runs real commands.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s is not installed", ErrUnavailable, name)
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return nil, fmt.Errorf("%w: %s failed: %s", ErrUnavailable, name, firstLine(ee.Stderr))
	}
	return out, err
}

func firstLine(b []byte) string {
	for i, c := range b {
		if c == '\n' {
			return string(b[:i])
		}
	}
	return string(b)
}

// overlayEndpoints turns overlay addresses ("100.64.0.2", or with a prefix
// length, "100.64.0.2/16") into endpoints of transport tr on port. Entries
// that do not parse are skipped.
func overlayEndpoints(tr string, addrs []string, port int) []transport.Endpoint {
	var eps []transport.Endpoint
	for _, s := range addrs {
		s, _, _ = strings.Cut(s, "/")
		ip, err := netip.ParseAddr(s)
		if err != nil {
			continue
		}
		eps = append(eps, transport.Endpoint{Transport: tr, Addr: net.JoinHostPort(ip.String(), strconv.Itoa(port))})
	}
	return eps
}

// hostLabel is the first label of a DNS name ("laptop.tail1.ts.net." gives
// "laptop"), or "" for an empty name.
func hostLabel(fqdn string) string {
	l, _, _ := strings.Cut(fqdn, ".")
	return l
}
