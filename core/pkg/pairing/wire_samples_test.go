package pairing

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateSamples = flag.Bool("update-samples", false, "rewrite testdata/wire.json")

// TestWireSamples records the one-shot code exchange lines as Go writes them
// (see the transfer package's TestWireSamples).
func TestWireSamples(t *testing.T) {
	b := func(n byte, size int) []byte { return bytes.Repeat([]byte{n}, size) }
	raw := func(v any) json.RawMessage { j, _ := json.Marshal(v); return j }
	checkSamples(t, map[string]json.RawMessage{
		"code_offer":   raw(msg{V: 1, Pub: b(1, 32), Spake: b(2, 32)}),
		"code_reply":   raw(msg{V: 1, Pub: b(3, 32), Spake: b(4, 32), Confirm: b(5, 32), Sig: b(6, 64)}),
		"code_confirm": raw(msg{V: 1, Confirm: b(7, 32), Sig: b(8, 64)}),
		"code_error":   raw(msg{V: 1, Error: "wrong code"}),
	})
}

func checkSamples(t *testing.T, samples map[string]json.RawMessage) {
	t.Helper()
	b, err := json.MarshalIndent(samples, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", "wire.json")
	if *updateSamples {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if old, err := os.ReadFile(path); err != nil || !bytes.Equal(old, b) {
		t.Fatalf("%s is out of date: go test -run TestWireSamples -update-samples (%v)", path, err)
	}
}
