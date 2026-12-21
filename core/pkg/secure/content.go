package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// ContentKey encrypts a session's chunks once for all recipients. It is
// delivered to each recipient wrapped with that recipient's pairwise key.
type ContentKey struct {
	key  []byte
	aead cipher.AEAD
	sid  []byte
}

// NewContentKey creates a random 256-bit content key for session sid.
func NewContentKey(sid []byte) (*ContentKey, error) {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	return contentKey(k, sid)
}

func contentKey(k, sid []byte) (*ContentKey, error) {
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &ContentKey{key: k, aead: a, sid: append([]byte(nil), sid...)}, nil
}

// Chunk flags; bound into the AAD.
const FlagCompressed uint32 = 1

// Each sealed chunk is nonce (12 random bytes) || ciphertext. A random nonce
// means no assumption about the plaintext ever repeating for an index (a
// chunk may be re-compressed differently after a restart or by a seeder).
// The AAD binds session, chunk index and flags. One content key seals far
// fewer than 2^32 chunks, the limit for random 96-bit GCM nonces.
func (c *ContentKey) aad(index uint64, flags uint32) []byte {
	b := append([]byte("halyard/chunk/v2|"), c.sid...)
	b = binary.BigEndian.AppendUint64(b, index)
	return binary.BigEndian.AppendUint32(b, flags)
}

// SealChunk encrypts a (possibly compressed) chunk.
func (c *ContentKey) SealChunk(index uint64, flags uint32, plain []byte) []byte {
	nonce := make([]byte, c.aead.NonceSize(), c.aead.NonceSize()+len(plain)+c.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return c.aead.Seal(nonce, nonce, plain, c.aad(index, flags))
}

// ErrDecrypt means a chunk failed authentication (corrupt or tampered).
var ErrDecrypt = errors.New("chunk failed authentication")

// OpenChunk decrypts and authenticates a chunk.
func (c *ContentKey) OpenChunk(index uint64, flags uint32, sealed []byte) ([]byte, error) {
	n := c.aead.NonceSize()
	if len(sealed) < n {
		return nil, ErrDecrypt
	}
	p, err := c.aead.Open(nil, sealed[:n], sealed[n:], c.aad(index, flags))
	if err != nil {
		return nil, ErrDecrypt
	}
	return p, nil
}

func wrapAEAD(pairKey, sid []byte) (cipher.AEAD, error) {
	wk, err := hkdf.Key(sha256.New, pairKey, sid, "halyard/content-key-wrap/v1", 32)
	if err != nil {
		return nil, err
	}
	b, err := aes.NewCipher(wk)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// Wrap encrypts the content key for one recipient's pairwise key.
func (c *ContentKey) Wrap(pairKey []byte) ([]byte, error) {
	a, err := wrapAEAD(pairKey, c.sid)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, c.key, c.sid), nil
}

// Unwrap recovers a content key wrapped for pairKey.
func Unwrap(pairKey, sid, wrapped []byte) (*ContentKey, error) {
	a, err := wrapAEAD(pairKey, sid)
	if err != nil {
		return nil, err
	}
	if len(wrapped) < a.NonceSize() {
		return nil, ErrDecrypt
	}
	k, err := a.Open(nil, wrapped[:a.NonceSize()], wrapped[a.NonceSize():], sid)
	if err != nil {
		return nil, ErrDecrypt
	}
	return contentKey(k, sid)
}

// Bytes returns the raw key so a sender can persist an unfinished session
// (0600, deleted when the session ends). Never log it.
func (c *ContentKey) Bytes() []byte { return append([]byte(nil), c.key...) }

// ContentKeyFromBytes restores a key saved with Bytes.
func ContentKeyFromBytes(k, sid []byte) (*ContentKey, error) {
	if len(k) != 32 {
		return nil, errors.New("content key must be 32 bytes")
	}
	return contentKey(append([]byte(nil), k...), sid)
}

// StreamKeys derives two content keys from a session's pairwise key, one
// per direction, for connections that carry chunks both ways (remote
// directory access, folder sync). label names the protocol.
func StreamKeys(pairKey, sid []byte, label string) (initiator, responder *ContentKey, err error) {
	if len(pairKey) != 32 {
		return nil, nil, errors.New("pair key must be 32 bytes")
	}
	k := func(dir string) (*ContentKey, error) {
		b, err := hkdf.Key(sha256.New, pairKey, sid, "halyard/"+label+"/"+dir, 32)
		if err != nil {
			return nil, err
		}
		return contentKey(b, sid)
	}
	if initiator, err = k("initiator"); err != nil {
		return nil, nil, err
	}
	responder, err = k("responder")
	return initiator, responder, err
}
