package secure

import (
	"crypto/ed25519"
	"errors"
	"io"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

// helloLabel prefixes what a hello signs.
const helloLabel = "halyard/hello/v1"

// ErrNoBinding means the connection has no channel binding, so a hello on it
// could be replayed elsewhere.
var ErrNoBinding = errors.New("hello needs a transport with a channel binding")

// SendHello proves this device's identity to a prober: its public key and a
// signature over helloLabel and the connection's channel binding (32 + 64
// bytes). It answers anyone; the device ID is not secret (mDNS announces it).
func SendHello(rw io.ReadWriter, self identity.Identity) error {
	cb, err := channelBinding(rw)
	if err != nil {
		return err
	}
	if len(cb) == 0 {
		return ErrNoBinding
	}
	_, err = rw.Write(append(self.Public(), self.Sign(append([]byte(helloLabel), cb...))...))
	return err
}

// ReadHello reads and checks a hello and returns the peer's public key.
func ReadHello(rw io.ReadWriter) (ed25519.PublicKey, error) {
	cb, err := channelBinding(rw)
	if err != nil {
		return nil, err
	}
	if len(cb) == 0 {
		return nil, ErrNoBinding
	}
	var b [ed25519.PublicKeySize + ed25519.SignatureSize]byte
	if _, err := io.ReadFull(rw, b[:]); err != nil {
		return nil, err
	}
	pub := ed25519.PublicKey(b[:ed25519.PublicKeySize])
	if !ed25519.Verify(pub, append([]byte(helloLabel), cb...), b[ed25519.PublicKeySize:]) {
		return nil, ErrAuth
	}
	return pub, nil
}
