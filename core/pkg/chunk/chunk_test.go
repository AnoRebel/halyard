package chunk

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
)

var small = Params{Polynomial: DefaultPolynomial, Min: 1 << 10, Avg: 4 << 10, Max: 16 << 10}

func split(t testing.TB, data []byte, p Params) [][]byte {
	c, err := New(bytes.NewReader(data), p)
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
		out = append(out, append([]byte(nil), b...))
	}
}

func fixtures() map[string][]byte {
	r := rand.New(rand.NewPCG(1, 2))
	random := make([]byte, 1<<20)
	for i := range random {
		random[i] = byte(r.Uint32())
	}
	text := []byte(strings.Repeat("The quick brown fox jumps over the lazy dog.\n", 20000))
	// "Video-like": incompressible frames with repeated headers.
	var video []byte
	for i := 0; i < 200; i++ {
		video = append(video, []byte("FRAMEHDR")...)
		video = append(video, random[i*4000:i*4000+4000]...)
	}
	return map[string][]byte{"random": random, "text": text, "video": video, "empty": nil, "tiny": []byte("x")}
}

func TestReassemblyAndBounds(t *testing.T) {
	for name, data := range fixtures() {
		chunks := split(t, data, small)
		if got := bytes.Join(chunks, nil); !bytes.Equal(got, data) {
			t.Fatalf("%s: reassembly differs", name)
		}
		for i, c := range chunks {
			if len(c) > small.Max || (i < len(chunks)-1 && len(c) < small.Min) {
				t.Fatalf("%s: chunk %d size %d out of bounds", name, i, len(c))
			}
		}
	}
}

func TestSameParamsSameBoundaries(t *testing.T) {
	data := fixtures()["random"]
	a, b := split(t, data, small), split(t, data, small)
	if len(a) != len(b) {
		t.Fatal("different chunk counts")
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			t.Fatalf("chunk %d differs", i)
		}
	}
}

func TestInsertionOnlyChangesNearbyChunks(t *testing.T) {
	data := fixtures()["random"]
	edited := append(append(append([]byte(nil), data[:500000]...), []byte("INSERTED")...), data[500000:]...)
	set := map[string]bool{}
	before := split(t, data, small)
	for _, c := range before {
		set[string(c)] = true
	}
	changed := 0
	for _, c := range split(t, edited, small) {
		if !set[string(c)] {
			changed++
		}
	}
	if changed > 3 {
		t.Fatalf("%d of %d chunks changed after a small insertion", changed, len(before))
	}
}

func TestValidate(t *testing.T) {
	if err := Default.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Params{
		{Polynomial: 0x3, Min: 1, Avg: 2, Max: 4},
		{Polynomial: DefaultPolynomial, Min: 10, Avg: 12, Max: 20},
		{Polynomial: DefaultPolynomial, Min: 10, Avg: 8, Max: 20},
	} {
		if p.Validate() == nil {
			t.Fatalf("accepted %+v", p)
		}
	}
}

func BenchmarkChunker(b *testing.B) {
	data := make([]byte, 64<<20)
	r := rand.New(rand.NewPCG(3, 4))
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		split(b, data, Default)
	}
}
