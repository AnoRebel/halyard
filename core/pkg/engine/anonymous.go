package engine

import "context"

// NewAnonymous starts an anonymous engine (Config.Anonymous) beside e, for
// one code transfer or link drop: it uses e's server, if any, and receives
// into e's receive folder, asking first as e does, but never hands files
// to a storage plugin (it loads none). The caller closes it.
func (e *Engine) NewAnonymous(ctx context.Context) (*Engine, error) {
	a, err := New(Config{Anonymous: true, Hidden: true, Chunking: e.cfg.Chunking, PeerPort: e.cfg.PeerPort, Overlays: []OverlaySource{}, Stats: e.cfg.Stats})
	if err != nil {
		return nil, err
	}
	s := e.ReceiveSettings()
	s.Store, s.Hidden = "", true
	if err := a.SetReceiveSettings(s); err != nil {
		a.Close()
		return nil, err
	}
	e.mu.Lock()
	url, token := e.rdvURL, e.rdvToken
	e.mu.Unlock()
	if url != "" {
		if err := a.UseRendezvous(ctx, url, token); err != nil {
			a.Close()
			return nil, err
		}
	}
	return a, nil
}
