package transfer

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/manifest"
)

var updateSamples = flag.Bool("update-samples", false, "rewrite testdata/wire.json")

// TestWireSamples records what this package puts on the wire, from its own
// types, for other implementations to check their parsers against (the web
// app's schemas read testdata/wire.json). Rewrite with -update-samples.
func TestWireSamples(t *testing.T) {
	seed := bytes.Repeat([]byte{2}, ed25519.SeedSize)
	key := ed25519.NewKeyFromSeed(seed)
	sender := manifest.Party{ID: "sender-id", Key: key.Public().(ed25519.PublicKey)}
	to := manifest.Party{ID: "recipient-id", Key: bytes.Repeat([]byte{3}, 32)}

	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "box", "empty"), 0o755)
	os.WriteFile(filepath.Join(dir, "box", "a.txt"), bytes.Repeat([]byte("halyard "), 300), 0o644)
	os.WriteFile(filepath.Join(dir, "box", "zero"), nil, 0o644)
	files, _, _, err := Prepare([]string{filepath.Join(dir, "box")}, Options{SessionID: "session-files", Sender: sender, Recipients: []manifest.Party{to}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range files.Files {
		files.Files[i].MTime = 1_766_300_000_000_000_000 // stable
	}
	text, err := PrepareText("hello from Go", "", Options{SessionID: "session-text", Sender: sender, Recipients: []manifest.Party{to}})
	if err != nil {
		t.Fatal(err)
	}
	drop, err := PrepareText("a link drop", "", Options{SessionID: "session-drop", Sender: sender, Drop: true})
	if err != nil {
		t.Fatal(err)
	}
	enc := func(m *manifest.Manifest) json.RawMessage {
		b, err := manifest.Encode(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	frame := func(kind string, msg any) json.RawMessage { // as wire.Conn.Send writes it
		m, _ := json.Marshal(msg)
		b, _ := json.Marshal(struct {
			T string          `json:"t"`
			M json.RawMessage `json:"m"`
		}{kind, m})
		return b
	}
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	fm := enc(files)
	size := int64(2400)
	samples := map[string]json.RawMessage{
		"manifest_files":     fm,
		"manifest_text":      enc(text),
		"manifest_link_drop": enc(drop),
		"offer":              frame("offer", offerMsg{Manifest: fm, Sig: SignManifest(func(b []byte) []byte { return ed25519.Sign(key, b) }, fm), Key: bytes.Repeat([]byte{7}, 60), Zstd: true}),
		"offer_transport":    frame("offer", offerMsg{Manifest: enc(text), Sig: bytes.Repeat([]byte{1}, 64)}),
		"accept":             frame("accept", acceptMsg{Zstd: true, Need: []byte{0xff, 0x01}}),
		"accept_text":        frame("accept", acceptMsg{}),
		"accept_lanes":       frame("accept", acceptMsg{Zstd: true, Need: []byte{0xff}, Lanes: MaxLanes}),
		"sent_lanes":         frame("sent", sentMsg{Round: 1, Lanes: []int{1, 3}}),
		"need":               frame("need", needMsg{Need: []byte{0x02}}),
		"decline":            frame("decline", declineMsg{Reason: "declined"}),
		"sent":               frame("sent", sentMsg{}),
		"offer_partial":      frame("offer", offerMsg{Manifest: fm, Sig: bytes.Repeat([]byte{1}, 64), Partial: true}),
		"accept_chosen":      frame("accept", acceptMsg{Zstd: true, Need: []byte{0x01}, Size: &size}),
		"partial":            frame("partial", partialMsg{Left: 2}),
		"complete":           frame("complete", struct{}{}),
		"drop_header_link":   raw(dropHeader{V: 1}),
		"drop_header_sealed": raw(dropHeader{V: 1, Seal: &dropSeal{Eph: bytes.Repeat([]byte{4}, 32), Key: bytes.Repeat([]byte{5}, 60)}}),
	}
	checkSamples(t, samples)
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
