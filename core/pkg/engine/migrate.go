package engine

import (
	"context"
	"net"
	"slices"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/transport"
	"github.com/wlynxg/anet"
)

// netCheckInterval is how often a session checks the device's addresses for
// a network change.
const netCheckInterval = 2 * time.Second

// localAddrs lists the device's interface addresses, sorted.
func localAddrs() []string {
	as, err := anet.InterfaceAddrs() // net's own fails on Android
	if err != nil {
		return nil
	}
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.String()
	}
	slices.Sort(out)
	return out
}

// followNetwork migrates conn to a new path whenever the device's addresses
// change, until ctx ends. A failed migration leaves the connection on its
// old path; if that path is gone the session fails and resumes on re-dial.
func (e *Engine) followNetwork(ctx context.Context, conn net.Conn) {
	m, ok := conn.(transport.Migrator)
	if !ok {
		return
	}
	addrs := e.netAddrs
	if addrs == nil {
		addrs = localAddrs
	}
	go func() {
		last := addrs()
		t := time.NewTicker(netCheckInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if now := addrs(); !slices.Equal(now, last) {
				last = now
				m.Migrate(ctx)
			}
		}
	}()
}
