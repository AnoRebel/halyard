package manifest

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func h(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func sample() *Manifest {
	return &Manifest{
		SchemaVersion: SchemaVersion,
		SessionID:     "s1",
		Sender:        Party{ID: "a", Key: h(1)},
		Recipients:    []Party{{ID: "b", Key: h(2)}, {ID: "c", Key: h(3)}},
		Mode:          "e2e",
		Compression:   true,
		Seeding:       true,
		Chunking:      Chunking{Algorithm: "rabin", Polynomial: 0x3DA3358B4DC173, Min: 4, Avg: 8, Max: 16},
		Files: []File{
			{Path: "dir", Type: "dir", Mode: 0o755},
			{Path: "dir/a.txt", Type: "file", Size: 20, Mode: 0o644, MTime: 123, FirstChunk: 0, ChunkCount: 2},
			{Path: "empty", Type: "file", FirstChunk: 2},
			{Path: "b.bin", Type: "file", Size: 5, FirstChunk: 2, ChunkCount: 1},
		},
		Chunks:     []Chunk{{h(4), 10}, {h(5), 10}, {h(6), 5}},
		Parts:      []Part{{0, 2}, {2, 1}},
		TotalSize:  25,
		MerkleRoot: h(9),
	}
}

func TestRoundTrip(t *testing.T) {
	m := sample()
	b, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m, got) {
		t.Fatalf("round trip differs:\n%+v\n%+v", m, got)
	}
	txt := &Manifest{SchemaVersion: 1, SessionID: "t", Recipients: []Party{{ID: "b"}}, Mode: "e2e",
		Text: &InlineText{ContentType: "text/plain; charset=utf-8", Data: "héllo"}}
	b, _ = Encode(txt)
	got, err = Decode(b)
	if err != nil || !reflect.DeepEqual(txt, got) {
		t.Fatalf("text round trip: %v", err)
	}
}

func TestUnknownVersion(t *testing.T) {
	_, err := Decode([]byte(`{"schema_version": 99}`))
	if !errors.Is(err, ErrUnknownVersion) || !strings.Contains(err.Error(), "99") {
		t.Fatalf("got %v", err)
	}
}

func TestRejectsBadManifests(t *testing.T) {
	cases := map[string]func(m *Manifest){
		"traversal":  func(m *Manifest) { m.Files[1].Path = "../x" },
		"absolute":   func(m *Manifest) { m.Files[1].Path = "/etc/passwd" },
		"windows":    func(m *Manifest) { m.Files[1].Path = `C:\x` },
		"unclean":    func(m *Manifest) { m.Files[1].Path = "dir//a.txt" },
		"duplicate":  func(m *Manifest) { m.Files[3].Path = "dir/a.txt" },
		"size":       func(m *Manifest) { m.Files[1].Size = 21 },
		"total":      func(m *Manifest) { m.TotalSize = 1 },
		"gap":        func(m *Manifest) { m.Files[3].FirstChunk = 3 },
		"orphan":     func(m *Manifest) { m.Chunks = append(m.Chunks, Chunk{h(7), 1}) },
		"short hash": func(m *Manifest) { m.Chunks[0].Hash = []byte{1} },
		"big chunk":  func(m *Manifest) { m.Chunks[0].Size = 17 },
		"mode":       func(m *Manifest) { m.Mode = "plain" },
		"parts":      func(m *Manifest) { m.Parts = []Part{{0, 1}} },
		"no root":    func(m *Manifest) { m.MerkleRoot = nil },
		"recipients": func(m *Manifest) { m.Recipients = nil },
		"dir data":   func(m *Manifest) { m.Files[0].Size = 1 },
		"bad bounds": func(m *Manifest) { m.Chunking.Min = 0 },
		"range ovfl": func(m *Manifest) { m.Files[3].ChunkCount = 5 },
		"type":       func(m *Manifest) { m.Files[1].Type = "symlink" },
		"part dir":   func(m *Manifest) { m.Files[2].Path = ".halyard-part/x/empty" },
		"PART DIR":   func(m *Manifest) { m.Files[2].Path = ".HALYARD-Part/x/empty" },
		"in a file":  func(m *Manifest) { m.Files[0].Path = "b.bin/d" },
	}
	for name, mutate := range cases {
		m := sample()
		mutate(m)
		if _, err := Encode(m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
