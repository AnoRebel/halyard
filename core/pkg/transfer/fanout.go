package transfer

import (
	"context"
	"sync"

	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// Link is a connected, authenticated recipient.
type Link struct {
	Conn *wire.Conn
	Peer secure.Peer
	Path string // transport path label for events
	// Relay is true when the connection runs through a relay (e2e only).
	Relay bool
	// Lane, if set, opens another authenticated connection to the same
	// peer for this session's chunks. It closes when ctx ends.
	Lane func(ctx context.Context) (*wire.Conn, error)
}

// SendAll serves every recipient concurrently. Recipients progress and fail
// independently; the result maps recipient ID to its error (nil = complete).
// A failed recipient's journal stays resumable on its side.
func (s *Sender) SendAll(ctx context.Context, links []Link) map[string]error {
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := make(map[string]error, len(links))
	for _, l := range links {
		wg.Go(func() {
			err := s.Serve(ctx, l)
			mu.Lock()
			out[l.Peer.ID] = err
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}
