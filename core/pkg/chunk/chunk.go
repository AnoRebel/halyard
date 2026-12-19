// Package chunk splits content into content-defined chunks. Boundaries
// depend only on the content and the recorded Params, so any two peers with
// the same Params cut identical chunks (needed for dedupe and sync).
package chunk

import (
	"errors"
	"fmt"
	"io"
	"math/bits"

	"github.com/restic/chunker"
)

// DefaultPolynomial is Halyard's fixed Rabin polynomial (degree 53,
// irreducible). It is recorded in every manifest and never changes silently.
const DefaultPolynomial uint64 = 0x3DA3358B4DC173

// Params are the chunking parameters recorded in a manifest.
type Params struct {
	Polynomial    uint64
	Min, Avg, Max int // bytes; Avg must be a power of two
}

// Default chunk bounds: 64 KiB / 256 KiB / 1 MiB.
var Default = Params{Polynomial: DefaultPolynomial, Min: 64 << 10, Avg: 256 << 10, Max: 1 << 20}

// Validate checks that p can be used.
func (p Params) Validate() error {
	pol := chunker.Pol(p.Polynomial)
	if pol.Deg() != 53 || !pol.Irreducible() {
		return errors.New("chunk: polynomial must be irreducible of degree 53")
	}
	if p.Min <= 0 || p.Min > p.Avg || p.Avg > p.Max || bits.OnesCount(uint(p.Avg)) != 1 {
		return fmt.Errorf("chunk: invalid bounds %d/%d/%d (avg must be a power of two)", p.Min, p.Avg, p.Max)
	}
	return nil
}

// Chunker yields successive chunks of a stream.
type Chunker interface {
	// Next returns the next chunk, or io.EOF after the last one. The slice
	// is only valid until the following call.
	Next() ([]byte, error)
}

type rabin struct {
	c   *chunker.Chunker
	buf []byte
}

// New returns a Chunker over r. This is the only place that knows the
// algorithm, so it can be swapped (e.g., FastCDC) behind the interface.
func New(r io.Reader, p Params) (Chunker, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	c := chunker.New(r, chunker.Pol(p.Polynomial),
		chunker.WithBoundaries(uint(p.Min), uint(p.Max)),
		chunker.WithAverageBits(bits.TrailingZeros(uint(p.Avg))))
	return &rabin{c: c, buf: make([]byte, p.Max)}, nil
}

func (r *rabin) Next() ([]byte, error) {
	c, err := r.c.Next(r.buf)
	if err != nil {
		return nil, err
	}
	return c.Data, nil
}
