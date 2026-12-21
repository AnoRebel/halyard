package proto

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var updateSamples = flag.Bool("update-samples", false, "rewrite testdata/wire.json")

// TestWireSamples records server messages as the server writes them (see
// the transfer package's TestWireSamples).
func TestWireSamples(t *testing.T) {
	at := time.Date(2026, 12, 21, 15, 17, 0, 0, time.UTC)
	enc := func(m Message, id string) json.RawMessage {
		j, err := Encode(m, id)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	checkSamples(t, map[string]json.RawMessage{
		"challenge":       enc(&Challenge{Nonce: bytes.Repeat([]byte{1}, 32)}, ""),
		"challenge_token": enc(&Challenge{Nonce: bytes.Repeat([]byte{1}, 32), TokenRequired: true}, ""),
		"welcome":         enc(&Welcome{DeviceID: "dev-1", STUN: "203.0.113.5:3478"}, ""),
		"welcome_no_stun": enc(&Welcome{DeviceID: "dev-1"}, ""),
		"error":           enc(&Error{Code: CodeNotFound, Message: "no such ticket"}, "7"),
		"error_bare":      enc(&Error{Code: CodeInternal}, "8"),
		"ticket":          enc(&Ticket{Ticket: "4821", Expires: at}, "2"),
		"peer":            enc(&Peer{DeviceID: "dev-2", Key: bytes.Repeat([]byte{2}, 32), Online: true, Transports: []string{"webrtc"}}, "3"),
		"peer_minimal":    enc(&Peer{DeviceID: "dev-2", Key: bytes.Repeat([]byte{2}, 32)}, "3"),
		"drop_created":    enc(&DropCreated{ID: "d1", URL: "https://s/v1/drops/d1", Token: "tok", Expires: at}, "4"),
		"signal_offer":    enc(&Signal{From: "dev-2", Kind: SignalOffer, Data: json.RawMessage(`{"session":"s1","sdp":"v=0"}`)}, ""),
		"signal_answer":   enc(&Signal{From: "dev-2", Kind: SignalAnswer, Data: json.RawMessage(`{"session":"s1","sdp":"v=0"}`)}, ""),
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
