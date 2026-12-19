package discovery

import (
	"context"
	"errors"
	"testing"
)

// Trimmed from real `tailscale status --json` output (field names as in
// tailscale.com/ipn/ipnstate v1.106.7).
const tsRunning = `{
  "BackendState": "Running",
  "Self": {"HostName": "me", "DNSName": "me.tail1234.ts.net.", "TailscaleIPs": ["100.64.0.1"], "Online": true},
  "Peer": {
    "nodekey:aa": {"HostName": "Laptop", "DNSName": "laptop.tail1234.ts.net.", "OS": "linux",
                   "TailscaleIPs": ["100.64.0.2", "fd7a:115c:a1e0::2"], "Online": true},
    "nodekey:bb": {"HostName": "phone", "DNSName": "phone.tail1234.ts.net.", "TailscaleIPs": ["100.64.0.3"], "Online": false},
    "nodekey:cc": null,
    "nodekey:dd": {"HostName": "noaddr", "DNSName": "noaddr.tail1234.ts.net.", "TailscaleIPs": [], "Online": true},
    "nodekey:ee": {"HostName": "badaddr", "TailscaleIPs": ["not-an-ip"], "Online": true},
    "nodekey:ff": {"HostName": "Headscale-Node", "DNSName": "", "TailscaleIPs": ["100.64.0.9"], "Online": true}
  }
}`

func fixed(out string, err error) Runner {
	return func(context.Context, string, ...string) ([]byte, error) { return []byte(out), err }
}

func TestTailscaleConnected(t *testing.T) {
	peers, err := Tailscale{Run: fixed(tsRunning, nil)}.Peers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Offline, null, address-less, and unparsable entries are skipped.
	if len(peers) != 2 {
		t.Fatalf("got %d peers: %+v", len(peers), peers)
	}
	h, l := peers[0], peers[1]
	if h.Name != "Headscale-Node" || l.Name != "laptop" {
		t.Fatalf("names: %q %q", h.Name, l.Name)
	}
	if l.Source != SourceTailscale || len(l.Endpoints) != 2 ||
		l.Endpoints[0].String() != "tailscale:100.64.0.2:47474" ||
		l.Endpoints[1].String() != "tailscale:[fd7a:115c:a1e0::2]:47474" {
		t.Fatalf("laptop: %+v", l)
	}
	if l.ID != "" {
		t.Fatal("overlay peers have no device ID before a probe")
	}
}

func TestTailscaleUnavailable(t *testing.T) {
	ctx := context.Background()
	for name, run := range map[string]Runner{
		"absent": func(ctx context.Context, _ string, args ...string) ([]byte, error) {
			return Exec(ctx, "halyard-no-such-tailscale", args...)
		},
		"stopped":   fixed(`{"BackendState": "Stopped", "Peer": null}`, nil),
		"loggedout": fixed(`{"BackendState": "NeedsLogin"}`, nil),
		"garbage":   fixed(`tailscaled not running`, nil),
	} {
		_, err := Tailscale{Run: run}.Peers(ctx)
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: err = %v, want ErrUnavailable", name, err)
		}
	}
}
