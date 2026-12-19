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
			err := s.Serve(ctx, l.Conn, l.Peer)
			mu.Lock()
			out[l.Peer.ID] = err
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}
