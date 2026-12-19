package secure

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"sync"
)

// ErrBadToken is returned for a token that is unknown, for another session,
// for another peer, or for an ended session.
var ErrBadToken = errors.New("invalid session token")

type tokenEntry struct {
	token []byte
	peer  ed25519.PublicKey
}

// Tokens lets a peer reconnect to a live session on a new path without
// pairing again. Tokens are bound to one session and one peer, and die with
// the session.
type Tokens struct {
	mu sync.Mutex
	m  map[string][]tokenEntry // session ID -> tokens
}

// Issue creates a token for peer in session sid.
func (t *Tokens) Issue(sid []byte, peer ed25519.PublicKey) ([]byte, error) {
	tok := make([]byte, 32)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string][]tokenEntry{}
	}
	t.m[string(sid)] = append(t.m[string(sid)], tokenEntry{tok, peer})
	return tok, nil
}

// Check verifies a reconnecting peer's token for session sid.
func (t *Tokens) Check(sid []byte, peer ed25519.PublicKey, tok []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, e := range t.m[string(sid)] {
		if subtle.ConstantTimeCompare(e.token, tok) == 1 && e.peer.Equal(peer) {
			return nil
		}
	}
	return ErrBadToken
}

// End invalidates every token of session sid.
func (t *Tokens) End(sid []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.m, string(sid))
}
