//go:build wasip1

// peerlist is a discovery plugin: it reports the peers listed in
// peers.txt inside each folder it may read (fs:read capabilities), one
// per line as "name host:port [host:port...]"; # starts a comment.
//
// plugin.json capabilities: ["discovery:provide", "fs:read:/etc/halyard"]
package main

import (
	"encoding/json"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/plugin/guest"
)

func main() {}

type peer struct {
	Name  string   `json:"name"`
	Addrs []string `json:"addrs"`
}

func init() {
	guest.Handle("discover", func(json.RawMessage) (any, error) {
		var caps []string
		if err := guest.Host("plugin.caps", nil, &caps); err != nil {
			return nil, err
		}
		peers := []peer{}
		for _, c := range caps {
			dir, ok := strings.CutPrefix(c, "fs:read:")
			if !ok {
				continue
			}
			var f struct{ Data []byte }
			if err := guest.Host("fs.read", map[string]string{"path": dir + "/peers.txt"}, &f); err != nil {
				continue // no list in this folder
			}
			for line := range strings.Lines(string(f.Data)) {
				fields := strings.Fields(strings.SplitN(line, "#", 2)[0])
				if len(fields) >= 2 {
					peers = append(peers, peer{Name: fields[0], Addrs: fields[1:]})
				}
			}
		}
		return peers, nil
	})
}
