// Package transfer runs sessions: preparing a manifest from local files,
// serving it to recipients, and receiving it with pause/resume.
package transfer

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"path/filepath"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/merkle"
)

// Options describe a session to prepare.
type Options struct {
	SessionID   string // generated when empty
	Sender      manifest.Party
	Recipients  []manifest.Party
	Mode        string // e2e (default) | transport | none
	Compression bool
	Seeding     bool
	Drop        bool         // a store-and-forward drop (e2e; no recipients for a link drop)
	Params      chunk.Params // zero value means chunk.Default
	Parts       int          // split into N parts (0 = no split)
	MaxPartSize int64        // or split into parts of about this size
	// Names sends inputs (as given) under another name than their own.
	Names map[string]string
	// Keep, when set, picks the files to send by their path in the
	// transfer (folders are always kept). See List.
	Keep func(rel string) bool
	// Open opens content:// inputs. Nil: every input is a path.
	Open Opener
}

// Sources maps manifest file index -> absolute source path (or content://
// source, see Opener).
type Sources map[int]string

// NewSessionID returns a random URL-safe session ID.
func NewSessionID() string {
	b := make([]byte, 15)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.EncodeToString(b))
}

func (o *Options) base() (*manifest.Manifest, error) {
	if o.SessionID == "" {
		o.SessionID = NewSessionID()
	}
	if o.Mode == "" {
		o.Mode = "e2e"
	}
	if o.Params == (chunk.Params{}) {
		o.Params = chunk.Default
	}
	if err := o.Params.Validate(); err != nil {
		return nil, err
	}
	if len(o.Recipients) == 0 && !o.Drop {
		return nil, errors.New("transfer: no recipients")
	}
	return &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		SessionID:     o.SessionID,
		Sender:        o.Sender,
		Recipients:    o.Recipients,
		Mode:          o.Mode,
		Compression:   o.Compression,
		Seeding:       o.Seeding,
		Drop:          o.Drop,
		Chunking: manifest.Chunking{Algorithm: "rabin", Polynomial: o.Params.Polynomial,
			Min: o.Params.Min, Avg: o.Params.Avg, Max: o.Params.Max},
	}, nil
}

// PrepareText builds a manifest carrying an inline text payload.
func PrepareText(text, contentType string, o Options) (*manifest.Manifest, error) {
	m, err := o.base()
	if err != nil {
		return nil, err
	}
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	m.Chunking = manifest.Chunking{}
	m.Text = &manifest.InlineText{ContentType: contentType, Data: text}
	return m, m.Validate()
}

// Prepare chunks and hashes the given files and directories. Directories are
// sent recursively under their base name. Symlinks and special files are
// skipped and returned in skipped.
func Prepare(inputs []string, o Options) (m *manifest.Manifest, src Sources, skipped []string, err error) {
	if m, err = o.base(); err != nil {
		return nil, nil, nil, err
	}
	src = Sources{}
	add := func(abs, rel string, d fs.FileInfo) error {
		switch {
		case d.IsDir():
			m.Files = append(m.Files, manifest.File{Path: rel, Type: "dir", Mode: uint32(d.Mode().Perm()), MTime: d.ModTime().UnixNano()})
			return nil
		case !d.Mode().IsRegular():
			skipped = append(skipped, abs)
			return nil
		}
		if o.Keep != nil && !o.Keep(rel) {
			return nil
		}
		f := manifest.File{Path: rel, Type: "file", Mode: uint32(d.Mode().Perm()), MTime: d.ModTime().UnixNano(), FirstChunk: len(m.Chunks)}
		fh, err := o.Open.open(abs)
		if err != nil {
			return err
		}
		defer fh.Close()
		c, err := chunk.New(io.NewSectionReader(fh, 0, math.MaxInt64), o.Params)
		if err != nil {
			return err
		}
		for {
			b, err := c.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return fmt.Errorf("read %s: %w", abs, err)
			}
			m.Chunks = append(m.Chunks, manifest.Chunk{Hash: merkle.HashChunk(b), Size: len(b)})
			f.ChunkCount++
			f.Size += int64(len(b))
		}
		src[len(m.Files)] = abs
		m.Files = append(m.Files, f)
		m.TotalSize += f.Size
		return nil
	}
	if err := walk(inputs, o.Names, o.Open, func(abs, rel string, info fs.FileInfo) error {
		if info.Mode()&fs.ModeSymlink != 0 {
			skipped = append(skipped, abs)
			return nil
		}
		return add(abs, rel, info)
	}); err != nil {
		return nil, nil, nil, err
	}
	hashes := make([][]byte, len(m.Chunks))
	for i, c := range m.Chunks {
		hashes[i] = c.Hash
	}
	m.MerkleRoot = merkle.Root(hashes)
	if m.Parts, err = SplitParts(m.Chunks, o.Parts, o.MaxPartSize); err != nil {
		return nil, nil, nil, err
	}
	return m, src, skipped, m.Validate()
}

// SplitParts divides chunks into contiguous parts: n parts of roughly equal
// size, or parts of at most about maxSize bytes. Boundaries fall on chunk
// edges, so sizes are approximate. Returns nil when no split is requested.
func SplitParts(chunks []manifest.Chunk, n int, maxSize int64) ([]manifest.Part, error) {
	switch {
	case n <= 0 && maxSize <= 0:
		return nil, nil
	case n > 0 && maxSize > 0:
		return nil, errors.New("transfer: give a part count or a part size, not both")
	case n > len(chunks):
		return nil, fmt.Errorf("transfer: cannot split %d chunks into %d parts", len(chunks), n)
	}
	var total int64
	for _, c := range chunks {
		total += int64(c.Size)
	}
	if n > 0 {
		maxSize = (total + int64(n) - 1) / int64(n)
	}
	var parts []manifest.Part
	cur := manifest.Part{}
	var size int64
	for i, c := range chunks {
		remainingChunks := len(chunks) - i
		remainingParts := n - len(parts) - 1
		if cur.ChunkCount > 0 && (size+int64(c.Size) > maxSize || (n > 0 && remainingChunks == remainingParts)) && (n == 0 || len(parts) < n-1) {
			parts = append(parts, cur)
			cur, size = manifest.Part{FirstChunk: i}, 0
		}
		cur.ChunkCount++
		size += int64(c.Size)
	}
	if cur.ChunkCount > 0 {
		parts = append(parts, cur)
	}
	return parts, nil
}

// walk visits every input and what's under it, with its path in the
// transfer (the input's base name or the one in names, then slash-separated).
func walk(inputs []string, names map[string]string, open Opener, f func(abs, rel string, info fs.FileInfo) error) error {
	tops := map[string]bool{}
	for _, in := range inputs {
		abs, base := in, SourceName(in)
		if !external(in) {
			var err error
			if abs, err = filepath.Abs(in); err != nil {
				return err
			}
			base = filepath.Base(abs)
		}
		if to, ok := names[in]; ok {
			if err := manifest.ValidName(to); err != nil {
				return err
			}
			base = to
		}
		if tops[base] {
			return fmt.Errorf("transfer: two inputs named %q", base)
		}
		tops[base] = true
		if external(in) {
			info, err := open.stat(in)
			if err == nil {
				err = f(in, base, info)
			}
			if err != nil {
				return err
			}
			continue
		}
		if err := filepath.Walk(abs, func(p string, info fs.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(abs, p)
			return f(p, path.Join(base, filepath.ToSlash(rel)), info)
		}); err != nil {
			return err
		}
	}
	return nil
}

// Listed is a regular file Prepare would send.
type Listed struct {
	Path string // in the transfer
	Size int64
}

// List returns the regular files Prepare would send for inputs, without
// reading them. names is Options.Names.
func List(inputs []string, names map[string]string) ([]Listed, error) {
	var out []Listed
	err := walk(inputs, names, nil, func(_, rel string, info fs.FileInfo) error {
		if info.Mode().IsRegular() {
			out = append(out, Listed{rel, info.Size()})
		}
		return nil
	})
	return out, err
}
