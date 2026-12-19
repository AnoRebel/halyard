// Package chunkcodec turns raw chunks into wire payloads and back:
// hash raw → compress (only if it shrinks and the peer supports zstd) →
// encrypt (e2e only). Receiving reverses it and verifies the raw hash.
// Ciphertext is never compressed.
package chunkcodec

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/AnoRebel/halyard/core/pkg/merkle"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/klauspost/compress/zstd"
)

// ErrCorrupt means a chunk did not decode to its recorded hash and size.
var ErrCorrupt = errors.New("chunk corrupt")

// Codec is safe for concurrent use. Create one per engine.
type Codec struct {
	enc *zstd.Encoder
	dec *zstd.Decoder
}

// New creates a codec. maxChunk bounds decompressed size (bomb protection).
func New(maxChunk int) (*Codec, error) {
	// Single-threaded encoding is deterministic: the same raw chunk always
	// compresses to the same bytes, which the chunk nonce scheme relies on.
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, err
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(0), zstd.WithDecoderMaxMemory(uint64(maxChunk)))
	if err != nil {
		return nil, err
	}
	return &Codec{enc: enc, dec: dec}, nil
}

// Seal prepares raw for the wire. compress says whether the receiving peer
// accepts zstd; ck is the session content key in e2e mode, else nil.
func (c *Codec) Seal(raw []byte, compress bool, ck *secure.ContentKey, index uint64) (flags uint32, payload []byte) {
	payload = raw
	if compress {
		if z := c.enc.EncodeAll(raw, nil); len(z) < len(raw) {
			payload, flags = z, secure.FlagCompressed
		}
	}
	if ck != nil {
		payload = ck.SealChunk(index, flags, payload)
	}
	return flags, payload
}

// Open reverses Seal and checks the result against the manifest's raw size
// and hash.
func (c *Codec) Open(payload []byte, flags uint32, ck *secure.ContentKey, index uint64, rawSize int, hash []byte) ([]byte, error) {
	var err error
	if ck != nil {
		if payload, err = ck.OpenChunk(index, flags, payload); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
	}
	raw := payload
	if flags&secure.FlagCompressed != 0 {
		if raw, err = c.dec.DecodeAll(payload, make([]byte, 0, rawSize)); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
	}
	if len(raw) != rawSize || !bytes.Equal(merkle.HashChunk(raw), hash) {
		return nil, ErrCorrupt
	}
	return raw, nil
}
