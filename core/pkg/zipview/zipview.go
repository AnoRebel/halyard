// Package zipview lists and unpacks a ZIP file that is only partly there: it
// says which ranges it still needs, so that a receiver can fetch the list of
// contents first and then only the files somebody wants.
//
// The archive comes from another device and is not trusted: entries that
// lead outside their folder and links are marked and never unpacked, and
// none unpacks to more than its stated size. Password protected files need
// the password only to unpack them (decrypt.go).
package zipview

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/manifest"
)

var (
	// ErrMissing is what the source's ReadAt returns (wrapped or not) for
	// data that isn't there yet.
	ErrMissing = errors.New("zipview: not there yet")
	// ErrDamaged: not a ZIP file, or one that can't be read.
	ErrDamaged = errors.New("not a ZIP file, or a damaged one")
	// ErrTooLarge: its list of contents is larger than maxList.
	ErrTooLarge = errors.New("the ZIP file holds too many files to list")
)

const (
	maxList = 32 << 20 // bytes of the list of contents
	// endLen is how much of the end is read to find the list.
	endLen = 65 << 10
	// maxProbes is how many reads outside the list are followed while
	// opening: archives with something in front need one.
	maxProbes = 8
)

// Range is a part of the ZIP file.
type Range struct{ Off, Len int64 }

// Why an entry can't be taken out (Entry.Refused).
const (
	RefusedLink   = "link"
	RefusedName   = "name"
	RefusedMethod = "method" // compressed or encrypted in a way we can't read
)

// Entry is one file in the archive.
type Entry struct {
	Index   int    `json:"index"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Locked  bool   `json:"locked,omitempty"` // needs a password
	Refused string `json:"refused,omitempty"`
	Saved   bool   `json:"saved,omitempty"` // for callers that keep track of it
}

// Archive is a ZIP file whose list of contents is there.
type Archive struct {
	Entries []Entry
	files   []*zip.File
	src     *tracker
}

// tracker notes the reads that found data missing: the zip package may
// swallow or wrap their errors.
type tracker struct {
	ra   io.ReaderAt
	size int64
	miss []Range
}

func (t *tracker) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off > t.size {
		return 0, ErrDamaged
	}
	n, err := t.ra.ReadAt(p, off)
	if errors.Is(err, ErrMissing) {
		t.miss = append(t.miss, Range{off, min(int64(len(p)), t.size-off)})
	}
	return n, err
}

func (t *tracker) taken() []Range {
	m := t.miss
	t.miss = nil
	return m
}

// Opener opens an archive step by step.
type Opener struct {
	src    *tracker
	probes int
}

// NewOpener opens the ZIP file of the given size read through ra.
func NewOpener(ra io.ReaderAt, size int64) *Opener {
	return &Opener{src: &tracker{ra: ra, size: size}}
}

// Open returns the archive, or the ranges to get before calling it again.
func (o *Opener) Open() (*Archive, []Range, error) {
	r, err := zip.NewReader(o.src, o.src.size)
	if miss := o.src.taken(); len(miss) > 0 {
		off := miss[0].Off
		rest := o.src.size - off
		switch {
		case rest <= endLen: // looking for the end
			off = max(0, o.src.size-endLen)
			return nil, []Range{{off, o.src.size - off}}, nil
		case rest <= maxList: // the list goes on until the end
			return nil, []Range{{off, rest}}, nil
		case o.probes >= maxProbes:
			return nil, nil, ErrTooLarge
		}
		o.probes++
		return nil, miss[:1], nil
	}
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) { // names are checked below
		return nil, nil, fmt.Errorf("%w: %v", ErrDamaged, err)
	}
	a := &Archive{src: o.src}
	for _, f := range r.File {
		name := strings.ToValidUTF8(strings.ReplaceAll(f.Name, `\`, "/"), "_")
		if strings.HasSuffix(name, "/") || f.Mode().IsDir() {
			continue
		}
		e := Entry{Index: len(a.files), Path: strings.TrimPrefix(name, "./"), Size: int64(f.UncompressedSize64), Locked: f.Flags&1 != 0}
		switch {
		case int64(f.UncompressedSize64) < 0 || f.CompressedSize64 > uint64(o.src.size):
			return nil, nil, ErrDamaged
		case f.Mode()&fs.ModeType != 0:
			e.Refused = RefusedLink
		case manifest.ValidPath(e.Path) != nil:
			e.Refused = RefusedName
		case method(f) != zip.Store && method(f) != zip.Deflate, f.Flags&(1<<6|1<<13) != 0, f.Method == methodAES && !e.Locked:
			e.Refused = RefusedMethod
		}
		a.Entries, a.files = append(a.Entries, e), append(a.files, f)
	}
	return a, nil, nil
}

func (a *Archive) file(i int) (*zip.File, error) {
	if i < 0 || i >= len(a.files) {
		return nil, fmt.Errorf("the ZIP file has no file %d", i)
	}
	if why := a.Entries[i].Refused; why != "" {
		return nil, fmt.Errorf("%q can't be taken out of the ZIP file (%s)", a.Entries[i].Path, why)
	}
	return a.files[i], nil
}

// headerSlack covers an entry's header, whose exact length is only known
// once it is read, and the record that may follow its data.
const headerSlack = 1024

// Need returns the ranges to get before the entries can be unpacked, none
// once they are all there. Get what it returns and call it again: an
// entry's exact place is known only from its header.
func (a *Archive) Need(entries []int) ([]Range, error) {
	return a.need(entries, func(f *zip.File) int64 { return int64(f.CompressedSize64) })
}

// need is Need for the first part of each entry's data.
func (a *Archive) need(entries []int, part func(*zip.File) int64) ([]Range, error) {
	var need []Range
	for _, i := range entries {
		f, err := a.file(i)
		if err != nil {
			return nil, err
		}
		off, err := f.DataOffset()
		if miss := a.src.taken(); len(miss) > 0 {
			need = append(need, a.clip(miss[0].Off, part(f)+int64(len(f.Name))+headerSlack))
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		const descriptor = 24 // the longest record after the data
		r := a.clip(off, part(f)+descriptor)
		if a.has(r) {
			continue
		}
		need = append(need, r)
	}
	return need, nil
}

// Spans returns the ranges of the entries whose exact place is known.
func (a *Archive) Spans(entries []int) []Range {
	var out []Range
	for _, i := range entries {
		if f, err := a.file(i); err == nil {
			if off, err := f.DataOffset(); err == nil {
				out = append(out, a.clip(off, int64(f.CompressedSize64)))
			}
		}
	}
	a.src.taken()
	return out
}

func (a *Archive) clip(off, n int64) Range { return Range{off, max(0, min(n, a.src.size-off))} }

// Has is implemented by sources that can tell without reading.
type Has interface{ Has(Range) bool }

func (a *Archive) has(r Range) bool {
	if h, ok := a.src.ra.(Has); ok {
		return h.Has(r)
	}
	_, err := a.src.ReadAt(make([]byte, r.Len), r.Off)
	return len(a.src.taken()) == 0 && (err == nil || err == io.EOF)
}

// Modified is when entry i was last changed.
func (a *Archive) Modified(i int) time.Time { return a.files[i].Modified }

// NeedToCheck returns the ranges to get before CheckPassword(entries).
func (a *Archive) NeedToCheck(entries []int) ([]Range, error) {
	return a.need(a.locked(entries), lockedHeader)
}

func (a *Archive) locked(entries []int) []int {
	var out []int
	for _, i := range entries {
		if i >= 0 && i < len(a.Entries) && a.Entries[i].Locked {
			out = append(out, i)
		}
	}
	return out
}

// CheckPassword returns ErrPassword if password doesn't open one of the
// entries. The older encryption lets one in 256 wrong ones pass; Unpack
// finds those.
func (a *Archive) CheckPassword(entries []int, password string) error {
	for _, i := range a.locked(entries) {
		f, err := a.file(i)
		if err != nil {
			return err
		}
		off, err := f.DataOffset()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		size := int64(f.CompressedSize64)
		if _, err := unlock(f, io.NewSectionReader(a.src, off, size), size, password, false); err != nil {
			return err
		}
	}
	return nil
}

// Unpack writes entry i to w and checks its checksum. What was written
// counts only if it returns nil.
func (a *Archive) Unpack(i int, password string, w io.Writer) error {
	f, err := a.file(i)
	if err != nil {
		return err
	}
	if a.Entries[i].Locked {
		n, err := a.unpackLocked(f, password, w)
		if err == nil && n != a.Entries[i].Size {
			err = fmt.Errorf("%w: wrong size", ErrDamaged)
		}
		if err != nil {
			return fmt.Errorf("%q in the ZIP file: %w", a.Entries[i].Path, err)
		}
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDamaged, err)
	}
	defer rc.Close()
	// The reader itself stops at the stated size; to the end, as the
	// checksum is compared there.
	n, err := io.Copy(w, rc)
	if err != nil {
		return fmt.Errorf("%q in the ZIP file: %w", a.Entries[i].Path, err)
	}
	if n != a.Entries[i].Size {
		return fmt.Errorf("%w: %q has the wrong size", ErrDamaged, a.Entries[i].Path)
	}
	return nil
}

// Folder is where the files of a ZIP file go: its path without the extension.
func Folder(zipPath string) string {
	dir, base := path.Split(zipPath)
	stem := strings.TrimSuffix(base, path.Ext(base))
	if stem == "" || stem == base {
		return dir + base + " files"
	}
	return dir + stem
}
