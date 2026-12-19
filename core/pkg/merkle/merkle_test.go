package merkle

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"testing"
)

func hashes(n int) [][]byte {
	var out [][]byte
	for i := 0; i < n; i++ {
		out = append(out, HashChunk([]byte(fmt.Sprintf("chunk-%d", i))))
	}
	return out
}

func TestRootDetectsCorruptionAndSwaps(t *testing.T) {
	for n := 1; n <= 9; n++ {
		hs := hashes(n)
		root := Root(hs)
		if err := Verify(hs, root); err != nil {
			t.Fatal(err)
		}
		for i := range hs {
			bad := append([][]byte(nil), hs...)
			bad[i] = HashChunk([]byte("corrupt"))
			if Verify(bad, root) == nil {
				t.Fatalf("n=%d: corrupted chunk %d not detected", n, i)
			}
		}
		if n > 1 {
			sw := append([][]byte(nil), hs...)
			sw[0], sw[n-1] = sw[n-1], sw[0]
			if Verify(sw, root) == nil {
				t.Fatalf("n=%d: swap not detected", n)
			}
		}
	}
}

func TestNoDuplicationAmbiguity(t *testing.T) {
	hs := hashes(3)
	dup := append(append([][]byte(nil), hs...), hs[2])
	if bytes.Equal(Root(hs), Root(dup)) {
		t.Fatal("[a b c] and [a b c c] share a root")
	}
	if Root(nil) != nil {
		t.Fatal("empty root must be nil")
	}
}

// TestVector pins the format for other implementations.
func TestVector(t *testing.T) {
	if got := hex.EncodeToString(HashChunk([]byte("abc"))); got != "6437b3ac38465133ffb63b75273a8db548c558465d79db03fd359c6cd5bd9d85" {
		t.Fatalf("BLAKE3(abc) = %s", got) // known BLAKE3 test value
	}
	if got := hex.EncodeToString(Root(hashes(5))); got != "9466d56d35d365ec155a33a42cf04efda4c8b2d9afedf0db34f4906eca757d1b" {
		t.Fatalf("root(chunk-0..4) = %s", got)
	}
}
