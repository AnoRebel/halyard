package chunkcodec

import (
	"bytes"
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/merkle"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/klauspost/compress/zstd"
)

var zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}

func newCodec(t *testing.T) *Codec {
	c, err := New(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCompressibleAndIncompressible(t *testing.T) {
	c := newCodec(t)
	text := []byte(strings.Repeat("compress me please ", 5000))
	noise := make([]byte, 64<<10)
	rand.Read(noise)
	for _, tc := range []struct {
		name     string
		raw      []byte
		peerZstd bool
		wantComp bool
	}{
		{"text", text, true, true},
		{"noise", noise, true, false},
		{"peer without zstd", text, false, false},
	} {
		flags, p := c.Seal(tc.raw, tc.peerZstd, nil, 0)
		if got := flags&secure.FlagCompressed != 0; got != tc.wantComp {
			t.Fatalf("%s: compressed=%v", tc.name, got)
		}
		if tc.wantComp && len(p) >= len(tc.raw) {
			t.Fatalf("%s: did not shrink", tc.name)
		}
		if !tc.wantComp && !bytes.Equal(p, tc.raw) {
			t.Fatalf("%s: raw payload altered", tc.name)
		}
		out, err := c.Open(p, flags, nil, 0, len(tc.raw), merkle.HashChunk(tc.raw))
		if err != nil || !bytes.Equal(out, tc.raw) {
			t.Fatalf("%s: round trip: %v", tc.name, err)
		}
	}
}

func TestHashSameCompressedOrRaw(t *testing.T) {
	c := newCodec(t)
	raw := []byte(strings.Repeat("abc", 10000))
	h := merkle.HashChunk(raw)
	f1, p1 := c.Seal(raw, true, nil, 0)
	f2, p2 := c.Seal(raw, false, nil, 0)
	if f1 == f2 {
		t.Fatal("expected one compressed and one raw")
	}
	for _, x := range []struct {
		f uint32
		p []byte
	}{{f1, p1}, {f2, p2}} {
		if _, err := c.Open(x.p, x.f, nil, 0, len(raw), h); err != nil {
			t.Fatal("same hash must verify both forms:", err)
		}
	}
}

func TestCompressThenEncrypt(t *testing.T) {
	c := newCodec(t)
	ck, _ := secure.NewContentKey([]byte("s"))
	raw := []byte(strings.Repeat("hello ", 10000))
	flags, sealed := c.Seal(raw, true, ck, 3)
	if flags&secure.FlagCompressed == 0 {
		t.Fatal("not compressed")
	}
	inner, err := ck.OpenChunk(3, flags, sealed)
	if err != nil || !bytes.HasPrefix(inner, zstdMagic) {
		t.Fatal("encryption must wrap the compressed frame")
	}
	if len(sealed) != len(inner)+16 {
		t.Fatal("ciphertext was transformed after encryption")
	}
	out, err := c.Open(sealed, flags, ck, 3, len(raw), merkle.HashChunk(raw))
	if err != nil || !bytes.Equal(out, raw) {
		t.Fatal("round trip failed")
	}
	// Deterministic: re-sealing gives identical bytes (nonce safety).
	if _, again := c.Seal(raw, true, ck, 3); !bytes.Equal(again, sealed) {
		t.Fatal("sealing is not deterministic")
	}
}

func TestCorruptionAndBombs(t *testing.T) {
	c := newCodec(t)
	raw := []byte(strings.Repeat("x", 4096))
	flags, p := c.Seal(raw, true, nil, 0)
	p[len(p)-1] ^= 0xff
	if _, err := c.Open(p, flags, nil, 0, len(raw), merkle.HashChunk(raw)); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corruption not detected: %v", err)
	}
	// A tiny frame that inflates to 64 MiB must be refused.
	enc, _ := zstd.NewWriter(nil)
	bomb := enc.EncodeAll(make([]byte, 64<<20), nil)
	if _, err := c.Open(bomb, secure.FlagCompressed, nil, 0, 10, merkle.HashChunk(nil)); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("bomb not refused: %v", err)
	}
}
