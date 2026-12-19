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

// Chunk flags; part of the nonce and AAD.
const FlagCompressed uint32 = 1

// The nonce is chunk index (8 bytes) || flags (4 bytes). A chunk may be sent
// compressed to one recipient and raw to another; including the flag keeps
// those two encryptions under distinct nonces. For a given (index, flags) the
// plaintext is always the same bytes, so re-sending reuses the nonce only for
// identical plaintext.
func chunkNonce(index uint64, flags uint32) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n, index)
	binary.BigEndian.PutUint32(n[8:], flags)
	return n
}

func (c *ContentKey) aad(index uint64, flags uint32) []byte {
	return append(append([]byte("halyard/chunk/v1|"), c.sid...), chunkNonce(index, flags)...)
}

// SealChunk encrypts a (possibly compressed) chunk.
func (c *ContentKey) SealChunk(index uint64, flags uint32, plain []byte) []byte {
	return c.aead.Seal(nil, chunkNonce(index, flags), plain, c.aad(index, flags))
}

// ErrDecrypt means a chunk failed authentication (corrupt or tampered).
var ErrDecrypt = errors.New("chunk failed authentication")

// OpenChunk decrypts and authenticates a chunk.
func (c *ContentKey) OpenChunk(index uint64, flags uint32, sealed []byte) ([]byte, error) {
	p, err := c.aead.Open(nil, chunkNonce(index, flags), sealed, c.aad(index, flags))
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
