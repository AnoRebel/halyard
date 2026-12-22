// Package manifest defines the versioned session manifest exchanged before
// any chunk, and its JSON codec. Decode validates everything a receiver must
// not trust: paths, chunk ranges, sizes.
package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

// SchemaVersion is the manifest version this build reads and writes.
const SchemaVersion = 1

// Manifest describes one transfer session.
type Manifest struct {
	SchemaVersion int         `json:"schema_version"`
	SessionID     string      `json:"session_id"`
	Sender        Party       `json:"sender"`
	Recipients    []Party     `json:"recipients"`
	Mode          string      `json:"mode"` // e2e | transport | none
	Compression   bool        `json:"compression"`
	Seeding       bool        `json:"seeding,omitempty"`
	Drop          bool        `json:"drop,omitempty"` // a store-and-forward drop; a link drop has no recipients
	Chunking      Chunking    `json:"chunking"`
	Files         []File      `json:"files,omitempty"`
	Chunks        []Chunk     `json:"chunks,omitempty"`
	Parts         []Part      `json:"parts,omitempty"`
	Text          *InlineText `json:"text,omitempty"`
	TotalSize     int64       `json:"total_size"`
	MerkleRoot    []byte      `json:"merkle_root,omitempty"`
	// Meta is free-form metadata a sender's manifest-transform plugin
	// attached (at most 32 keys, values up to 1 KiB). Signed with the rest.
	Meta map[string]string `json:"meta,omitempty"`
}

// Party is a device in the session.
type Party struct {
	ID  string `json:"id"`
	Key []byte `json:"key"` // ed25519 public key
}

// Chunking records how chunk boundaries were cut, so peers can reproduce them.
type Chunking struct {
	Algorithm  string `json:"algorithm"` // "rabin"
	Polynomial uint64 `json:"polynomial"`
	Min        int    `json:"min"`
	Avg        int    `json:"avg"`
	Max        int    `json:"max"`
}

// File is one entry. Files own a contiguous chunk range; directories own none.
type File struct {
	Path       string `json:"path"` // relative, slash-separated
	Type       string `json:"type"` // "file" | "dir"
	Size       int64  `json:"size"`
	Mode       uint32 `json:"mode"`  // permission bits
	MTime      int64  `json:"mtime"` // unix nanoseconds
	FirstChunk int    `json:"first_chunk"`
	ChunkCount int    `json:"chunk_count"`
}

// Chunk is identified by the BLAKE3 hash of its raw content.
type Chunk struct {
	Hash []byte `json:"hash"`
	Size int    `json:"size"` // raw size
}

// Part is a user-facing split: a contiguous chunk range.
type Part struct {
	FirstChunk int `json:"first_chunk"`
	ChunkCount int `json:"chunk_count"`
}

// InlineText carries a small text/clipboard payload inside the manifest.
type InlineText struct {
	ContentType string `json:"content_type"`
	Data        string `json:"data"`
}

// MaxInlineText bounds inline text payloads.
const MaxInlineText = 1 << 20

// Encode validates and serializes m.
func Encode(m *Manifest) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// ErrUnknownVersion is returned for an unsupported schema_version.
var ErrUnknownVersion = errors.New("manifest: unsupported schema_version")

// Decode parses and validates a manifest from an untrusted peer.
func Decode(b []byte) (*Manifest, error) {
	var head struct {
		V int `json:"schema_version"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	if head.V != SchemaVersion {
		return nil, fmt.Errorf("%w %d (supported: %d)", ErrUnknownVersion, head.V, SchemaVersion)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

func bad(format string, a ...any) error { return fmt.Errorf("manifest: "+format, a...) }

// Validate checks internal consistency and path safety.
func (m *Manifest) Validate() error {
	if m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%w %d", ErrUnknownVersion, m.SchemaVersion)
	}
	if m.SessionID == "" {
		return bad("missing session_id")
	}
	if len(m.Meta) > 32 {
		return bad("%d meta keys", len(m.Meta))
	}
	for k, v := range m.Meta {
		if len(k) > 64 || len(v) > 1024 {
			return bad("meta %.40q too long", k)
		}
	}
	switch m.Mode {
	case "e2e", "transport", "none":
	default:
		return bad("invalid mode %q", m.Mode)
	}
	if len(m.Recipients) == 0 && !m.Drop {
		return bad("no recipients")
	}
	if m.Drop && m.Mode != "e2e" {
		return bad("drops are e2e only")
	}
	if m.Text != nil {
		if len(m.Files) > 0 || len(m.Chunks) > 0 {
			return bad("text payload cannot carry files")
		}
		if len(m.Text.Data) > MaxInlineText {
			return bad("inline text exceeds %d bytes", MaxInlineText)
		}
		return nil
	}
	if len(m.Chunks) > 0 {
		c := m.Chunking
		if c.Min <= 0 || c.Min > c.Avg || c.Avg > c.Max {
			return bad("invalid chunking bounds")
		}
	}
	seen := map[string]string{} // path -> type
	next := 0
	var total int64
	for _, f := range m.Files {
		if err := ValidPath(f.Path); err != nil {
			return err
		}
		if seen[f.Path] != "" {
			return bad("duplicate path %q", f.Path)
		}
		seen[f.Path] = f.Type
		switch f.Type {
		case "dir":
			if f.ChunkCount != 0 || f.Size != 0 {
				return bad("directory %q has data", f.Path)
			}
			continue
		case "file":
		default:
			return bad("invalid type %q for %q", f.Type, f.Path)
		}
		if f.Size < 0 || f.ChunkCount < 0 || f.FirstChunk != next {
			return bad("chunk range of %q out of order", f.Path)
		}
		var sz int64
		for _, c := range m.Chunks[min(next, len(m.Chunks)):min(next+f.ChunkCount, len(m.Chunks))] {
			sz += int64(c.Size)
		}
		next += f.ChunkCount
		if next > len(m.Chunks) || sz != f.Size {
			return bad("size of %q does not match its chunks", f.Path)
		}
		total += f.Size
	}
	if next != len(m.Chunks) {
		return bad("chunks not owned by any file")
	}
	for p := range seen {
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			if seen[d] == "file" {
				return bad("%q is inside file %q", p, d)
			}
		}
	}
	for i, c := range m.Chunks {
		if len(c.Hash) != 32 || c.Size <= 0 || (m.Chunking.Max > 0 && c.Size > m.Chunking.Max) {
			return bad("invalid chunk %d", i)
		}
	}
	if total != m.TotalSize {
		return bad("total_size %d does not match files (%d)", m.TotalSize, total)
	}
	if len(m.Chunks) > 0 && len(m.MerkleRoot) != 32 {
		return bad("missing merkle_root")
	}
	next = 0
	for _, p := range m.Parts {
		if p.FirstChunk != next || p.ChunkCount <= 0 {
			return bad("parts must cover chunks contiguously")
		}
		next += p.ChunkCount
	}
	if len(m.Parts) > 0 && next != len(m.Chunks) {
		return bad("parts do not cover all chunks")
	}
	return nil
}

// PartDir is the folder inside a destination that holds a receiver's
// partial data: no manifest path may be in it.
const PartDir = ".halyard-part"

// ValidPath rejects absolute, empty, non-clean, or escaping paths,
// Windows drive/backslash forms, and paths in PartDir.
func ValidPath(p string) error {
	switch {
	case p == "" || p == "." || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.Contains(p, "\x00"):
		return bad("unsafe path %q", p)
	case len(p) >= 2 && p[1] == ':':
		return bad("unsafe path %q", p)
	case path.Clean(p) != p:
		return bad("unsafe path %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return bad("unsafe path %q", p)
		}
	}
	if first, _, _ := strings.Cut(p, "/"); strings.EqualFold(first, PartDir) { // case-insensitive file systems too
		return bad("reserved path %q", p)
	}
	return nil
}
