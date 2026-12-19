// Package proptest holds cross-package property tests: whatever the input,
// chunking, sealing (compressed or not, encrypted or not) and reassembly
// give back exactly the original bytes, and the Merkle root verifies.
package proptest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/chunkcodec"
	"github.com/AnoRebel/halyard/core/pkg/merkle"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// small bounds give many chunks per input, so boundaries get exercised.
var small = chunk.Params{Polynomial: chunk.DefaultPolynomial, Min: 1 << 10, Avg: 4 << 10, Max: 16 << 10}

func fixtures(rng *rand.Rand) map[string][]byte {
	random := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(rng.Uint32())
		}
		return b
	}
	var logs strings.Builder
	for i := range 4000 {
		fmt.Fprintf(&logs, "2026-12-19T10:%02d:%02dZ INFO request id=%d status=%d bytes=%d\n", i/60%60, i%60, rng.IntN(1e6), 200+rng.IntN(5)*100, rng.IntN(1<<20))
	}
	// "Binary with structure": random blocks separated by zero runs.
	var mixed []byte
	for range 40 {
		mixed = append(mixed, random(rng.IntN(5000))...)
		mixed = append(mixed, make([]byte, rng.IntN(3000))...)
	}
	return map[string][]byte{
		"empty":          {},
		"one byte":       {0x42},
		"below min":      random(small.Min - 1),
		"exactly max":    random(small.Max),
		"max plus one":   random(small.Max + 1),
		"zeros":          make([]byte, 200<<10),
		"random":         random(300<<10 + rng.IntN(1<<10)),
		"log text":       []byte(logs.String()),
		"mixed":          mixed,
		"repeated block": bytes.Repeat(random(7000), 30),
	}
}

func split(t *testing.T, data []byte, p chunk.Params) [][]byte {
	t.Helper()
	c, err := chunk.New(bytes.NewReader(data), p)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for {
		b, err := c.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, bytes.Clone(b))
	}
}

func TestPropertyChunkSealReassemble(t *testing.T) {
	codec, err := chunkcodec.New(small.Max)
	if err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(8) {
		rng := rand.New(rand.NewPCG(seed, 0x6861_6c79))
		for name, data := range fixtures(rng) {
			t.Run(fmt.Sprintf("seed%d/%s", seed, name), func(t *testing.T) {
				chunks := split(t, data, small)
				if len(chunks) == 0 && len(data) > 0 {
					t.Fatal("no chunks for non-empty input")
				}
				for i, c := range chunks {
					if len(c) == 0 || len(c) > small.Max || (len(c) < small.Min && i != len(chunks)-1) {
						t.Fatalf("chunk %d has size %d outside %d..%d", i, len(c), small.Min, small.Max)
					}
				}
				// Same input, same boundaries (receivers and dedupe rely on it).
				if again := split(t, data, small); len(again) != len(chunks) {
					t.Fatalf("chunking not deterministic: %d vs %d chunks", len(again), len(chunks))
				}

				sid := []byte(fmt.Sprintf("prop-%d", seed))
				ck, err := secure.NewContentKey(sid)
				if err != nil {
					t.Fatal(err)
				}
				hashes := make([][]byte, len(chunks))
				var got []byte
				for i, raw := range chunks {
					hashes[i] = merkle.HashChunk(raw)
					// Alternate modes: plain/compressed × transport/e2e.
					var key *secure.ContentKey
					if i%2 == 1 {
						key = ck
					}
					flags, payload := codec.Seal(raw, i%4 >= 2, key, uint64(i))
					opened, err := codec.Open(payload, flags, key, uint64(i), len(raw), hashes[i])
					if err != nil {
						t.Fatalf("chunk %d: %v", i, err)
					}
					got = append(got, opened...)
				}
				if !bytes.Equal(got, data) {
					t.Fatalf("reassembled %d bytes differ from %d input bytes", len(got), len(data))
				}
				if len(hashes) > 0 {
					if err := merkle.Verify(hashes, merkle.Root(hashes)); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

// TestPropertyLocalEditKeepsMostChunks checks the reason for content-defined
// chunking: inserting bytes in the middle changes only chunks near the edit.
func TestPropertyLocalEditKeepsMostChunks(t *testing.T) {
	for seed := range uint64(4) {
		rng := rand.New(rand.NewPCG(seed, 7))
		data := fixtures(rng)["random"]
		at := len(data) / 2
		edited := append(append(bytes.Clone(data[:at]), []byte("inserted bytes")...), data[at:]...)
		before := map[string]bool{}
		for _, c := range split(t, data, small) {
			before[string(merkle.HashChunk(c))] = true
		}
		after := split(t, edited, small)
		changed := 0
		for _, c := range after {
			if !before[string(merkle.HashChunk(c))] {
				changed++
			}
		}
		if changed > 3 {
			t.Errorf("seed %d: %d of %d chunks changed after a 14-byte insert", seed, changed, len(after))
		}
	}
}
