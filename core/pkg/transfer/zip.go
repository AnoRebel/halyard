package transfer

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

// Choice is which files of a transfer to receive. The zero value keeps an
// earlier choice, or takes everything.
type Choice struct {
	Files []int       `json:"files"` // indexes in the manifest
	Zips  []ZipChoice `json:"zips,omitempty"`
	// Names are new names for files and folders. In a ZIP file, a path
	// starts with the ZIP file's own: "photos.zip/beach".
	Names manifest.Names `json:"names,omitempty"`
}

// ZipChoice takes only some files out of a ZIP file; they are saved
// unpacked, in a folder named after it.
type ZipChoice struct {
	File    int   `json:"file"`    // index in the manifest
	Entries []int `json:"entries"` // zipview.Entry.Index
	// Password opens protected entries. It stays in memory.
	Password string `json:"password,omitempty"`
}

// Empty reports whether c chooses nothing in particular.
func (c Choice) Empty() bool { return c.Files == nil && len(c.Zips) == 0 }

// Inside looks into the ZIP files of an offered transfer, fetching only what
// that takes. An error that ends the connection ends the transfer, too.
type Inside interface {
	List(file int) ([]zipview.Entry, error)
	// CheckPassword returns zipview.ErrPassword for a wrong one.
	CheckPassword(ZipChoice) error
	// Err is why the connection ended, if it did.
	Err() error
}

// zips reads the ZIP files of a session being received.
type zips struct {
	j        *journal.Journal
	openers  map[int]*zipview.Opener
	open     map[int]*zipview.Archive
	password map[int]string
	fetch    func(chunks []int) error // gets chunks from the sender now
	broken   error                    // the connection's end, as fetch saw it
	problems []string                 // what couldn't be unpacked
}

func newZips(j *journal.Journal, fetch func([]int) error) *zips {
	return &zips{j: j, openers: map[int]*zipview.Opener{}, open: map[int]*zipview.Archive{}, password: map[int]string{}, fetch: fetch}
}

// archive returns the ZIP file fi once its list of contents is there, or
// the ranges to get first.
func (z *zips) archive(fi int) (*zipview.Archive, []zipview.Range, error) {
	if a := z.open[fi]; a != nil {
		return a, nil, nil
	}
	files := z.j.Manifest().Files
	if fi < 0 || fi >= len(files) || files[fi].Type == "dir" {
		return nil, nil, fmt.Errorf("the transfer has no file %d", fi)
	}
	if z.openers[fi] == nil {
		z.openers[fi] = zipview.NewOpener(z.j.Reader(fi), files[fi].Size)
	}
	a, need, err := z.openers[fi].Open()
	if a != nil {
		z.open[fi] = a
		err = z.j.SaveList(fi, a.Entries)
	}
	return a, need, err
}

// Err implements Inside.
func (z *zips) Err() error { return z.broken }

func (z *zips) chunks(fi int, rs []zipview.Range) []int {
	var out []int
	for _, r := range rs {
		out = append(out, z.j.ChunksIn(fi, r)...)
	}
	return out
}

func (z *zips) get(fi int, rs []zipview.Range) error {
	err := z.fetch(z.chunks(fi, rs))
	if err != nil {
		z.broken = err
	}
	return err
}

// List implements Inside.
func (z *zips) List(fi int) ([]zipview.Entry, error) {
	for {
		a, need, err := z.archive(fi)
		if err != nil {
			return nil, err
		}
		if a != nil {
			return a.Entries, nil
		}
		if err := z.get(fi, need); err != nil {
			return nil, err
		}
	}
}

// CheckPassword implements Inside.
func (z *zips) CheckPassword(c ZipChoice) error {
	if _, err := z.List(c.File); err != nil {
		return err
	}
	a := z.open[c.File]
	for {
		need, err := a.NeedToCheck(c.Entries)
		if err != nil {
			return err
		}
		if len(need) == 0 {
			return a.CheckPassword(c.Entries, c.Password)
		}
		if err := z.get(c.File, need); err != nil {
			return err
		}
	}
}

// want asks the journal for the chunks the chosen entries still take. An
// archive that can't be read is given up on.
func (z *zips) want() error {
	var chunks []int
	pending := z.j.PendingZips()
	for _, fi := range slices.Sorted(maps.Keys(pending)) {
		a, need, err := z.archive(fi)
		if a != nil {
			need, err = a.Need(pending[fi])
		}
		if err != nil {
			z.problem(z.j.Manifest().Files[fi].Path, err)
			if err := z.j.EndZip(fi, false); err != nil {
				return err
			}
			continue
		}
		chunks = append(chunks, z.chunks(fi, need)...)
	}
	return z.j.Want(append(chunks, z.stored(pending)...))
}

// stored are the chunks that already arrived for the pending entries: they
// count towards the transfer's size.
func (z *zips) stored(pending map[int][]int) []int {
	var out []int
	for fi, entries := range pending {
		if a := z.open[fi]; a != nil {
			for _, c := range z.chunks(fi, a.Spans(entries)) {
				if z.j.Have(c) {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

func (z *zips) problem(what string, err error) {
	z.problems = append(z.problems, fmt.Sprintf("%s: %v", what, err))
}

// unpack saves the chosen entries, whose chunks are all there. One that
// can't be unpacked is left out and reported; the others are saved.
func (z *zips) unpack(policy journal.Collision) (paths []string, err error) {
	pending := z.j.PendingZips()
	for _, fi := range slices.Sorted(maps.Keys(pending)) {
		a := z.open[fi]
		for _, i := range pending[fi] {
			p, err := z.j.Unpack(fi, i, a.Entries[i].Path, a.Modified(i), policy, func(w io.Writer) error {
				return a.Unpack(i, z.password[fi], w)
			})
			if err != nil {
				z.problem(a.Entries[i].Path, err)
				continue
			}
			paths = append(paths, p)
		}
		taken := z.j.TakenFrom(fi)
		whole := !slices.ContainsFunc(a.Entries, func(e zipview.Entry) bool {
			return !slices.Contains(taken, e.Index)
		})
		if err := z.j.EndZip(fi, whole); err != nil {
			return paths, err
		}
	}
	return paths, nil
}
