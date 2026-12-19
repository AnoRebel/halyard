// Package merkle hashes chunks with BLAKE3 and builds the session Merkle root.
//
// Format (other implementations must match):
//   - chunk hash = BLAKE3-256(raw chunk content)
//   - leaf node  = BLAKE3-256(0x00 || chunk hash)
//   - inner node = BLAKE3-256(0x01 || left || right)
//   - at each level an odd last node is promoted unchanged (never
//     duplicated, which would let different chunk lists share a root)
//   - zero chunks have no root (nil)
package merkle

import (
	"bytes"
	"errors"

	"github.com/zeebo/blake3"
)

// HashChunk returns the BLAKE3-256 hash of a chunk's raw content.
func HashChunk(raw []byte) []byte {
	h := blake3.Sum256(raw)
	return h[:]
}

func node(prefix byte, parts ...[]byte) []byte {
	h := blake3.New()
	h.Write([]byte{prefix})
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

// Root computes the Merkle root over chunk hashes in manifest order.
func Root(hashes [][]byte) []byte {
	if len(hashes) == 0 {
		return nil
	}
	level := make([][]byte, len(hashes))
	for i, h := range hashes {
		level[i] = node(0x00, h)
	}
	for len(level) > 1 {
		next := level[:0:0]
		for i := 0; i+1 < len(level); i += 2 {
			next = append(next, node(0x01, level[i], level[i+1]))
		}
		if len(level)%2 == 1 {
			next = append(next, level[len(level)-1])
		}
		level = next
	}
	return level[0]
}

// ErrMismatch is returned when chunk hashes do not produce the expected root.
var ErrMismatch = errors.New("merkle root mismatch")

// Verify checks hashes against root.
func Verify(hashes [][]byte, root []byte) error {
	if !bytes.Equal(Root(hashes), root) {
		return ErrMismatch
	}
	return nil
}
