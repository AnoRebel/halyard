package secure

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateSamples = flag.Bool("update-samples", false, "rewrite testdata/wire.json")

// TestWireSamples records the handshake messages as Go writes them (see the
// transfer package's TestWireSamples).
func TestWireSamples(t *testing.T) {
	b := func(n byte, size int) []byte { return bytes.Repeat([]byte{n}, size) }
	raw := func(v any) json.RawMessage { j, _ := json.Marshal(v); return j }
	checkSamples(t, map[string]json.RawMessage{
		"hs_hello":   raw(hsMsg{V: 1, Session: []byte("session-1"), Pub: b(1, 32), Eph: b(2, 32)}),
		"hs_reply":   raw(hsMsg{V: 1, Pub: b(3, 32), Eph: b(4, 32), Sig: b(5, 64)}),
		"hs_confirm": raw(hsMsg{V: 1, Sig: b(6, 64)}),
		"hs_error":   raw(hsMsg{V: 1, Error: "authentication failed"}),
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
