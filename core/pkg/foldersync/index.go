package foldersync

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
)

// Entry is one path in a folder's index. A deleted file stays as a
// tombstone (Deleted, DeletedAt) until both devices agree it's gone.
type Entry struct {
	Path      string           `json:"path"`
	Type      string           `json:"type"` // "file" | "dir"
	Size      int64            `json:"size,omitempty"`
	Mode      uint32           `json:"mode,omitempty"`
	MTime     int64            `json:"mtime,omitempty"` // unix nanoseconds
	ID        string           `json:"id,omitempty"`    // content ID (remotefs.ContentID)
	Chunks    []manifest.Chunk `json:"chunks,omitempty"`
	Deleted   bool             `json:"deleted,omitempty"`
	DeletedAt int64            `json:"deleted_at,omitempty"`
}

// State is what the sync compares: "f:<content id>" for a file, "d" for a
// folder, "" for nothing there (never existed, or deleted).
func (e Entry) State() string {
	switch {
	case e.Deleted:
		return ""
	case e.Type == "dir":
		return "d"
	}
	return "f:" + e.ID
}

// When is the entry's time for the newest policy: its modification time,
// or when it was deleted.
func (e Entry) When() int64 {
	if e.Deleted {
		return e.DeletedAt
	}
	return e.MTime
}

// Index is a folder's entries by path (slash-separated, relative).
type Index map[string]Entry

// Base is the state of each path both devices agreed at the last sync.
type Base map[string]string

func readJSON(file string, v any) error {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// LoadIndex reads a pair's saved index (empty if none yet).
func (s *Store) LoadIndex(id string) (Index, error) {
	ix := Index{}
	return ix, readJSON(filepath.Join(s.Dir(id), "index.json"), &ix)
}

// SaveIndex persists a pair's index.
func (s *Store) SaveIndex(id string, ix Index) error {
	return writeJSON(filepath.Join(s.Dir(id), "index.json"), ix)
}

// LoadBase reads a pair's base (empty before the first sync).
func (s *Store) LoadBase(id string) (Base, error) {
	b := Base{}
	return b, readJSON(filepath.Join(s.Dir(id), "base.json"), &b)
}

// SaveBase persists a pair's base.
func (s *Store) SaveBase(id string, b Base) error {
	return writeJSON(filepath.Join(s.Dir(id), "base.json"), b)
}

// Wanted reports whether a path is synced under the pair's filters:
// left out if it is in a skipped folder, or an exclude pattern matches the
// path, a folder it is in, or one of its names;
// with include patterns, a file must match one (folders are always
// walked). Names starting with .halyard- are never synced.
func (p Pair) Wanted(rel string, dir bool) bool {
	parts := strings.Split(rel, "/")
	for _, n := range parts {
		if strings.HasPrefix(n, remotefs.TempPrefix) {
			return false
		}
	}
	for _, k := range p.Skip {
		if rel == k || strings.HasPrefix(rel, k+"/") {
			return false
		}
	}
	for _, g := range p.Exclude {
		for i := range parts {
			if ok, _ := path.Match(g, strings.Join(parts[:i+1], "/")); ok {
				return false
			}
		}
		for _, n := range parts {
			if ok, _ := path.Match(g, n); ok {
				return false
			}
		}
	}
	if dir || len(p.Include) == 0 {
		return true
	}
	for _, g := range p.Include {
		if ok, _ := path.Match(g, rel); ok {
			return true
		}
		if ok, _ := path.Match(g, parts[len(parts)-1]); ok {
			return true
		}
	}
	return false
}

// Scan reads the pair's folder into a new index. Files whose size and
// modification time match prev keep their chunks without being read again;
// entries in prev that are gone become tombstones. Symlinks and other
// special files are skipped (they aren't synced).
func Scan(p Pair, prev Index, now time.Time) (Index, error) {
	ix := Index{}
	err := filepath.WalkDir(p.Root, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			if full == p.Root {
				return err
			}
			return nil // unreadable: left as it was in prev below
		}
		if full == p.Root {
			return nil
		}
		rel, _ := filepath.Rel(p.Root, full)
		rel = filepath.ToSlash(rel)
		if !p.Wanted(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		e := Entry{Path: rel, Type: "file", Size: fi.Size(), Mode: uint32(fi.Mode().Perm()), MTime: fi.ModTime().UnixNano()}
		if d.IsDir() {
			ix[rel] = Entry{Path: rel, Type: "dir", Mode: e.Mode}
			return nil
		}
		if old, ok := prev[rel]; ok && !old.Deleted && old.Type == "file" && old.Size == e.Size && old.MTime == e.MTime {
			e.ID, e.Chunks = old.ID, old.Chunks
			ix[rel] = e
			return nil
		}
		f, err := os.Open(full)
		if err != nil {
			return nil
		}
		defer f.Close()
		cs, err := remotefs.Chunks(f, p.Chunking)
		if err != nil {
			return nil
		}
		e.ID, e.Chunks = remotefs.ContentID(cs), cs
		ix[rel] = e
		return nil
	})
	if err != nil {
		return nil, err
	}
	for rel, old := range prev {
		if _, ok := ix[rel]; ok {
			continue
		}
		if !p.Wanted(rel, old.Type == "dir") {
			continue
		}
		if old.Deleted {
			ix[rel] = old
			continue
		}
		if _, err := os.Lstat(filepath.Join(p.Root, filepath.FromSlash(rel))); err == nil {
			ix[rel] = old // there but unreadable this time: unchanged
			continue
		}
		old.Deleted, old.DeletedAt, old.Chunks = true, now.UnixNano(), nil
		ix[rel] = old
	}
	return ix, nil
}

// Changes lists the paths whose state differs from the base, with their
// new state ("" = deleted).
func Changes(ix Index, base Base) map[string]string {
	out := map[string]string{}
	for p, e := range ix {
		if e.State() != base[p] {
			out[p] = e.State()
		}
	}
	for p, st := range base {
		if _, ok := ix[p]; !ok && st != "" {
			out[p] = "" // gone without a tombstone (an index from before)
		}
	}
	return out
}

// Prune drops tombstones both devices agree on (nothing to remember).
func (ix Index) Prune(base Base) {
	for p, e := range ix {
		if e.Deleted && base[p] == "" {
			delete(ix, p)
		}
	}
}
