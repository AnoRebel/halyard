package foldersync

import (
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/remotefs"
)

// maxFolders bounds a listing; the folders past it are left out of it.
const maxFolders = 5000

// Folder is a folder inside a synced one, to choose what to sync.
type Folder struct {
	Path    string `json:"path"`              // slash-separated, inside the synced folder
	Files   int    `json:"files"`             // in it and the folders below
	Bytes   int64  `json:"bytes"`             // their size
	Here    bool   `json:"here"`              // on this device; if not, the counts are the other device's
	Skipped bool   `json:"skipped,omitempty"` // left out on this device, itself or a folder it is in
}

type totals struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// count adds a file to every folder it is in.
func count(m map[string]totals, file string, size int64) {
	for d := path.Dir(file); d != "."; d = path.Dir(d) {
		t := m[d]
		m[d] = totals{t.Files + 1, t.Bytes + size}
	}
}

func (s *Store) thereFile(id string) string { return filepath.Join(s.Dir(id), "there.json") }

// saveThere remembers the other device's folders, so one that isn't here
// yet can be left out before it arrives.
func (s *Store) saveThere(id string, remote Index) error {
	m := map[string]totals{}
	for k, e := range remote {
		switch {
		case e.Deleted:
		case e.Type == "dir":
			m[k] = m[k]
		default:
			count(m, k, e.Size)
		}
	}
	return writeJSON(s.thereFile(id), m)
}

// Folders lists the folders inside pair id's folder, by path: those on
// this device, those the other had at the last run started here (or
// preview), and those left out. Patterns the pair excludes aren't listed.
func (s *Store) Folders(id string) ([]Folder, error) {
	p, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	all := p
	all.Skip = nil
	here := map[string]totals{}
	err = filepath.WalkDir(p.Root, func(full string, d fs.DirEntry, err error) error {
		if full == p.Root {
			return err
		}
		if err != nil {
			return nil // unreadable
		}
		rel, _ := filepath.Rel(p.Root, full)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(d.Name(), remotefs.TempPrefix) || !all.Wanted(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			here[rel] = here[rel]
		} else if fi, err := d.Info(); err == nil && d.Type().IsRegular() {
			count(here, rel, fi.Size())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	there := map[string]totals{}
	if err := readJSON(s.thereFile(id), &there); err != nil {
		return nil, err
	}
	// What only the other device has counts in the folders around it too.
	extra := map[string]totals{}
	for k, t := range there {
		_, ok := here[k]
		if _, up := here[path.Dir(k)]; ok || !up || !all.Wanted(k, true) {
			continue // here, or counted with the missing folder around it
		}
		for d := path.Dir(k); d != "."; d = path.Dir(d) {
			extra[d] = totals{extra[d].Files + t.Files, extra[d].Bytes + t.Bytes}
		}
	}
	names := map[string]bool{}
	for k := range here {
		names[k] = true
	}
	for k := range there {
		if all.Wanted(k, true) {
			names[k] = true
		}
	}
	for _, k := range p.Skip {
		names[k] = true
	}
	for k := range maps.Clone(names) { // a listed folder's parents are listed
		for d := path.Dir(k); d != "."; d = path.Dir(d) {
			names[d] = true
		}
	}
	out := make([]Folder, 0, len(names))
	for k := range names {
		t, ok := here[k]
		if !ok {
			t = there[k]
		}
		t.Files, t.Bytes = t.Files+extra[k].Files, t.Bytes+extra[k].Bytes
		out = append(out, Folder{Path: k, Files: t.Files, Bytes: t.Bytes, Here: ok, Skipped: !p.Wanted(k, true)})
	}
	// Parents first, each followed by what's inside it.
	slices.SortFunc(out, func(a, b Folder) int { return slices.Compare(strings.Split(a.Path, "/"), strings.Split(b.Path, "/")) })
	return out[:min(len(out), maxFolders)], nil
}
