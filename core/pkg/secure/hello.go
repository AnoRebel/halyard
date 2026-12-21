package secure

import (
	"crypto/ed25519"
	"errors"
	"io"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

// helloLabel prefixes what a hello signs; a prober's hello uses its own
// label, so neither side can send the other's hello back as its own.
const (
	helloLabel      = "halyard/hello/v1"
	probeHelloLabel = "halyard/probe-hello/v1"
)

// ErrNoBinding means the connection has no channel binding, so a hello on it
// could be replayed elsewhere.
var ErrNoBinding = errors.New("hello needs a transport with a channel binding")

// SendHello proves this device's identity to a prober: its public key and a
// signature over helloLabel and the connection's channel binding (32 + 64
// bytes).
func SendHello(rw io.ReadWriter, self identity.Identity) error {
	return sendHello(rw, self, helloLabel)
}

// SendProbeHello is the prober's hello, sent first: a hidden device answers
// only provers it is paired with.
func SendProbeHello(rw io.ReadWriter, self identity.Identity) error {
	return sendHello(rw, self, probeHelloLabel)
}

// ReadHello reads and checks a hello and returns the peer's public key.
func ReadHello(rw io.ReadWriter) (ed25519.PublicKey, error) { return readHello(rw, helloLabel) }

// ReadProbeHello reads and checks a prober's hello.
func ReadProbeHello(rw io.ReadWriter) (ed25519.PublicKey, error) {
	return readHello(rw, probeHelloLabel)
}

func sendHello(rw io.ReadWriter, self identity.Identity, label string) error {
	cb, err := channelBinding(rw)
	if err != nil {
		return err
	}
	if len(cb) == 0 {
		return ErrNoBinding
	}
	_, err = rw.Write(append(self.Public(), self.Sign(append([]byte(label), cb...))...))
	return err
}

func readHello(rw io.ReadWriter, label string) (ed25519.PublicKey, error) {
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
	if !ed25519.Verify(pub, append([]byte(label), cb...), b[ed25519.PublicKeySize:]) {
		return nil, ErrAuth
	}
	return pub, nil
}
