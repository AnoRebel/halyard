// Package secure holds session security: encryption modes, the authenticated
// session handshake, the shared content key, chunk encryption, and reconnect
// tokens.
package secure

import (
	"errors"
	"fmt"
)

// Mode is a session's encryption mode.
type Mode string

const (
	ModeE2E       Mode = "e2e"       // app-layer AES-256-GCM (default)
	ModeTransport Mode = "transport" // rely on TLS 1.3 / QUIC / DTLS
	ModeNone      Mode = "none"      // plaintext; direct LAN/overlay only
)

// ParseMode parses a mode name; "" means the default, e2e.
func ParseMode(s string) (Mode, error) {
	switch Mode(s) {
	case "", ModeE2E:
		return ModeE2E, nil
	case ModeTransport, ModeNone:
		return Mode(s), nil
	}
	return "", fmt.Errorf("unknown encryption mode %q (want e2e, transport, or none)", s)
}

// ErrRelayNeedsE2E is returned when a non-e2e session would use a relay.
var ErrRelayNeedsE2E = errors.New("only end-to-end encrypted (e2e) sessions may use a relay")

// CheckPath reports whether mode may run over a path. Only e2e may traverse a
// relay.
func (m Mode) CheckPath(relay bool) error {
	if relay && m != ModeE2E {
		return ErrRelayNeedsE2E
	}
	return nil
}

// CheckMatch rejects a manifest whose mode differs from the negotiated one.
func CheckMatch(negotiated, manifest Mode) error {
	if negotiated != manifest {
		return fmt.Errorf("encryption mode mismatch: negotiated %s, manifest says %s", negotiated, manifest)
	}
	return nil
}
