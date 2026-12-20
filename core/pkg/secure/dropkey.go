package secure

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"errors"

	"filippo.io/edwards25519"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

// Store-and-forward drops sealed to a device: the content key is wrapped
// for the device's identity key, converted to X25519 (the birational map
// age uses for ssh-ed25519 recipients), with a fresh ephemeral key per drop.
// Unlike live sessions this has no forward secrecy: whoever later steals
// the device key can open drops it has not deleted.

func deviceX25519(pub ed25519.PublicKey) (*ecdh.PublicKey, error) {
	p, err := new(edwards25519.Point).SetBytes(pub)
	if err != nil {
		return nil, errors.New("secure: invalid device key")
	}
	return ecdh.X25519().NewPublicKey(p.BytesMontgomery())
}

func selfX25519(self identity.Identity) (*ecdh.PrivateKey, error) {
	h := sha512.Sum512(self.Seed())
	return ecdh.X25519().NewPrivateKey(h[:32]) // clamped by X25519 itself
}

func dropKey(shared, eph, to []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, shared, append(append([]byte(nil), eph...), to...), "halyard/drop/v1/device-key", 32)
}

// SealToDevice wraps c for the device with identity key to: it returns the
// ephemeral public key and the wrapped content key.
func (c *ContentKey) SealToDevice(to ed25519.PublicKey) (eph, wrapped []byte, err error) {
	rp, err := deviceX25519(to)
	if err != nil {
		return nil, nil, err
	}
	e, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	shared, err := e.ECDH(rp)
	if err != nil {
		return nil, nil, err
	}
	k, err := dropKey(shared, e.PublicKey().Bytes(), rp.Bytes())
	if err != nil {
		return nil, nil, err
	}
	wrapped, err = c.Wrap(k)
	return e.PublicKey().Bytes(), wrapped, err
}

// OpenFromDevice recovers a content key sealed to self for session sid.
func OpenFromDevice(self identity.Identity, sid, eph, wrapped []byte) (*ContentKey, error) {
	priv, err := selfX25519(self)
	if err != nil {
		return nil, err
	}
	ep, err := ecdh.X25519().NewPublicKey(eph)
	if err != nil {
		return nil, ErrDecrypt
	}
	shared, err := priv.ECDH(ep)
	if err != nil {
		return nil, ErrDecrypt
	}
	k, err := dropKey(shared, eph, priv.PublicKey().Bytes())
	if err != nil {
		return nil, err
	}
	return Unwrap(k, sid, wrapped)
}
