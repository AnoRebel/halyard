package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Synthetic `netbird status --json` output, field names and value formats as
// in NetBird 0.85.2 (lazy connections on: most peers are "Idle").
const nbStatusTmpl = `{
  "peers": {"total": 5, "connected": 1, "details": [
    {"fqdn": "laptop.netbird.cloud", "netbirdIp": "100.92.0.2", "netbirdIpv6": "fd00:4e42::2",
     "status": "Connected", "connectionType": "P2P"},
    {"fqdn": "nas.netbird.cloud", "netbirdIp": "100.92.0.3", "netbirdIpv6": "", "status": "Idle", "connectionType": "-"},
    null,
    {"fqdn": "broken.netbird.cloud", "netbirdIp": "", "netbirdIpv6": "", "status": "Connecting"},
    {"fqdn": "bad.netbird.cloud", "netbirdIp": "nope", "status": "Idle"}
  ]},
  "cliVersion": "0.85.2", "daemonVersion": "0.85.2", "daemonStatus": "Connected",
  "management": {"url": "MGMT", "connected": true, "error": ""},
  "signal": {"url": "MGMT", "connected": true, "error": ""},
  "netbirdIp": "100.92.0.1/16", "fqdn": "me.netbird.cloud"
}`

func TestNetBirdConnected(t *testing.T) {
	for _, mgmt := range []string{
		"https://api.netbird.io:443",             // NetBird cloud
		"https://netbird.example.internal:33073", // self-hosted management
	} {
		out := strings.ReplaceAll(nbStatusTmpl, "MGMT", mgmt)
		peers, err := NetBird{Run: fixed(out, nil)}.Peers(context.Background())
		if err != nil {
			t.Fatal(mgmt, err)
		}
		if len(peers) != 2 {
			t.Fatalf("%s: got %d peers: %+v", mgmt, len(peers), peers)
		}
		l, n := peers[0], peers[1]
		if l.Name != "laptop" || l.Source != SourceNetBird || len(l.Endpoints) != 2 ||
			l.Endpoints[0].String() != "netbird:100.92.0.2:47474" ||
			l.Endpoints[1].String() != "netbird:[fd00:4e42::2]:47474" {
			t.Fatalf("laptop: %+v", l)
		}
		// Idle (lazy) peers are listed; the probe decides reachability.
		if n.Name != "nas" || len(n.Endpoints) != 1 {
			t.Fatalf("nas: %+v", n)
		}
	}
}

func TestNetBirdUnavailable(t *testing.T) {
	ctx := context.Background()
	for name, run := range map[string]Runner{
		"absent": func(ctx context.Context, _ string, args ...string) ([]byte, error) {
			return Exec(ctx, "halyard-no-such-netbird", args...)
		},
		"disconnected": fixed(`{"daemonStatus": "Idle", "peers": {"details": []}}`, nil),
		"needslogin":   fixed(`{"daemonStatus": "NeedsLogin"}`, nil),
		"garbage":      fixed(`Error: failed to connect to daemon`, nil),
	} {
		if _, err := (NetBird{Run: run}).Peers(ctx); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: err = %v, want ErrUnavailable", name, err)
		}
	}
}
