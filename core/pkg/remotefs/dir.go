// Package remotefs serves a directory to another device (remote directory
// access, and the file operations folder sync uses) and is its client.
package remotefs

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/grants"
)

// TempPrefix starts the names of files being written; they're never listed.
const TempPrefix = ".halyard-"

// ErrNotFound is returned for a name inside the root that doesn't exist.
var ErrNotFound = errors.New("not found")

// ErrDenied is grants.ErrDenied: one error for every way out of the root.
var ErrDenied = grants.ErrDenied

// Entry describes a file or folder.
type Entry struct {
	Name  string `json:"name"` // base name in a listing; the path given otherwise
	Type  string `json:"type"` // "file" | "dir"
	Size  int64  `json:"size"`
	Mode  uint32 `json:"mode"`
	MTime int64  `json:"mtime"` // unix nanoseconds
}

// Dir confines every operation to one directory. It's built on os.Root:
// names can't climb out with "..", be absolute, or follow a symlink that
// leaves the root, and a symlink swapped in mid-operation can't redirect it.
type Dir struct{ r *os.Root }

// OpenDir opens root (an absolute, canonical directory).
func OpenDir(root string) (*Dir, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	return &Dir{r: r}, nil
}

// Close releases the directory.
func (d *Dir) Close() error { return d.r.Close() }

// Clean checks a remote name: slash-separated, relative, no "..", no
// backslash, no NUL. "" and "/" mean the root. It returns the name to use.
func Clean(name string) (string, error) {
	if strings.ContainsAny(name, "\\\x00") {
		return "", ErrDenied
	}
	if name == "" || name == "/" || name == "." {
		return ".", nil
	}
	if strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':') {
		return "", ErrDenied
	}
	for _, p := range strings.Split(name, "/") {
		if p == ".." {
			return "", ErrDenied
		}
	}
	c := path.Clean(name)
	if strings.HasPrefix(path.Base(c), TempPrefix) {
		return "", ErrNotFound
	}
	return c, nil
}

// fail turns an os error into what a remote device may see.
func fail(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return ErrNotFound
	default:
		return ErrDenied // escapes, permission, loops: say nothing more
	}
}

func entry(name string, fi fs.FileInfo) Entry {
	t := "file"
	if fi.IsDir() {
		t = "dir"
	}
	return Entry{Name: name, Type: t, Size: fi.Size(), Mode: uint32(fi.Mode().Perm()), MTime: fi.ModTime().UnixNano()}
}

// Stat describes name. Symlinks are followed (inside the root only);
// anything that isn't a regular file or folder is denied.
func (d *Dir) Stat(name string) (Entry, error) {
	c, err := Clean(name)
	if err != nil {
		return Entry{}, err
	}
	fi, err := d.r.Stat(c)
	if err != nil {
		return Entry{}, fail(err)
	}
	if !fi.Mode().IsRegular() && !fi.IsDir() {
		return Entry{}, ErrDenied
	}
	return entry(c, fi), nil
}

// List returns a folder's entries by name, leaving out names being written
// and entries that can't be described (a symlink leaving the root, a
// socket): they aren't there as far as the remote device can tell.
func (d *Dir) List(name string) ([]Entry, error) {
	c, err := Clean(name)
	if err != nil {
		return nil, err
	}
	f, err := d.r.Open(c)
	if err != nil {
		return nil, fail(err)
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, fail(err)
	}
	sort.Strings(names)
	out := []Entry{}
	for _, n := range names {
		if strings.HasPrefix(n, TempPrefix) {
			continue
		}
		e, err := d.Stat(path.Join(c, n))
		if err != nil {
			continue
		}
		e.Name = n
		out = append(out, e)
	}
	return out, nil
}

// Open opens a regular file for reading.
func (d *Dir) Open(name string) (*os.File, Entry, error) {
	e, err := d.Stat(name)
	if err != nil {
		return nil, Entry{}, err
	}
	if e.Type != "file" {
		return nil, Entry{}, ErrDenied
	}
	f, err := d.r.Open(e.Name)
	if err != nil {
		return nil, Entry{}, fail(err)
	}
	return f, e, nil
}

// Part opens (creating it if needed) the file a write of name with content
// hash goes to before it's renamed into place. Keeping it lets an
// interrupted write continue: the chunks already in it are checked, not
// sent again. The folder is created if missing.
func (d *Dir) Part(name, hash string) (*os.File, string, error) {
	c, err := Clean(name)
	if err != nil {
		return nil, "", err
	}
	if c == "." {
		return nil, "", ErrDenied
	}
	if err := d.r.MkdirAll(path.Dir(c), 0o755); err != nil {
		return nil, "", fail(err)
	}
	part := path.Join(path.Dir(c), TempPrefix+hash+".part")
	f, err := d.r.OpenFile(part, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, "", fail(err)
	}
	return f, part, nil
}

// Commit renames a finished part file onto name with mode and mtime. The
// rename is atomic: readers see the old file or the whole new one.
func (d *Dir) Commit(part, name string, mode uint32, mtime int64) error {
	c, err := Clean(name)
	if err != nil {
		return err
	}
	if fi, err := d.r.Lstat(c); err == nil && fi.IsDir() {
		return ErrDenied // never replace a folder with a file
	}
	if mode == 0 {
		mode = 0o644
	}
	// Not on Android: its shared storage has no modes, and Root.Chmod uses
	// fchmodat2, for which older versions kill the app (seccomp, SIGSYS).
	if runtime.GOOS != "android" {
		if err := d.r.Chmod(part, os.FileMode(mode&0o777)); err != nil {
			return fail(err)
		}
	}
	if mtime != 0 {
		t := time.Unix(0, mtime)
		d.r.Chtimes(part, t, t)
	}
	return fail(d.r.Rename(part, c))
}

// Mkdir creates a folder (and its parents).
func (d *Dir) Mkdir(name string) error {
	c, err := Clean(name)
	if err != nil {
		return err
	}
	return fail(d.r.MkdirAll(c, 0o755))
}

// Remove deletes a file or an empty folder.
func (d *Dir) Remove(name string) error {
	c, err := Clean(name)
	if err != nil {
		return err
	}
	if c == "." {
		return ErrDenied
	}
	return fail(d.r.Remove(c))
}

// Rename moves a file within the root (conflict copies).
func (d *Dir) Rename(from, to string) error {
	f, err := Clean(from)
	if err != nil {
		return err
	}
	t, err := Clean(to)
	if err != nil {
		return err
	}
	return fail(d.r.Rename(f, t))
}

// WriteFile writes data to name (replacing it), creating missing folders.
func (d *Dir) WriteFile(name string, data []byte) error {
	c, err := Clean(name)
	if err != nil {
		return err
	}
	if c == "." {
		return ErrDenied
	}
	if dir := path.Dir(c); dir != "." {
		if err := d.r.MkdirAll(dir, 0o755); err != nil {
			return fail(err)
		}
	}
	return fail(d.r.WriteFile(c, data, 0o644))
}
