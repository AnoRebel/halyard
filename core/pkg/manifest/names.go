package manifest

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

// Names are new names a receiver gives to files and folders of a transfer:
// by path as sent ("trip/a.jpg", "trip"), the name to save it under. A new
// name for a folder counts for everything in it.
type Names map[string]string

// Apply returns where p goes.
func (n Names) Apply(p string) string {
	if len(n) == 0 {
		return p
	}
	parts := strings.Split(p, "/")
	out := make([]string, len(parts))
	for i, name := range parts {
		out[i] = name
		if to, ok := n[strings.Join(parts[:i+1], "/")]; ok {
			out[i] = to
		}
	}
	return strings.Join(out, "/")
}

// With returns n with more added; more wins.
func (n Names) With(more Names) Names {
	out := maps.Clone(n)
	if out == nil {
		out = Names{}
	}
	maps.Copy(out, more)
	return out
}

// Check refuses names that can't be saved on every system, and ones that
// would put two of files in the same place, or a file in place of a folder.
func (n Names) Check(files []File) error {
	for from, to := range n {
		if err := ValidName(to); err != nil && to != path.Base(from) { // its own name is no worse than before
			return err
		}
	}
	type entry struct{ from, to, kind string }
	seen := map[string]entry{} // by path as file systems that ignore case see it
	put := func(from, to, kind string) error {
		old, ok := seen[strings.ToLower(to)]
		if ok && (old.kind != "dir" || kind != "dir") && (old.from != old.to || from != to) {
			return fmt.Errorf("%q and %q can't both be saved as %q", old.from, from, to)
		}
		if !ok || kind != "dir" {
			seen[strings.ToLower(to)] = entry{from, to, kind}
		}
		return nil
	}
	for _, f := range files {
		to := n.Apply(f.Path)
		if to != f.Path {
			if err := ValidPath(to); err != nil {
				return err
			}
		}
		if err := put(f.Path, to, f.Type); err != nil {
			return err
		}
		for d, o := path.Dir(f.Path), path.Dir(to); d != "."; d, o = path.Dir(d), path.Dir(o) {
			if err := put(d, o, "dir"); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidName refuses names for a file or folder that can't be saved on every
// system.
func ValidName(s string) error {
	bad := s == "" || len(s) > 255 || strings.ContainsAny(s, `/\:*?"<>|`) || strings.ContainsFunc(s, unicode.IsControl) ||
		strings.HasSuffix(s, ".") || strings.TrimSpace(s) != s || strings.EqualFold(s, PartDir) || !filepath.IsLocal(s)
	if bad {
		return fmt.Errorf("%q can't be used as a name", s)
	}
	return nil
}
