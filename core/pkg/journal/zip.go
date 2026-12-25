package journal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/atomicfile"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

// Files taken out of a ZIP file of the session: the journal remembers which
// (indexes in the ZIP's list of contents), reads the ZIP while it is only
// partly there, and saves the files.

// PendingZips are the entries still to be unpacked, by ZIP file.
func (j *Journal) PendingZips() map[int][]int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.meta.pendingZips()
}

func (mt meta) pendingZips() map[int][]int {
	out := map[int][]int{}
	for fi, want := range mt.Zips {
		if _, saved := mt.Placed[fi]; saved {
			continue
		}
		for _, e := range want {
			if !slices.Contains(mt.Unpacked[fi], e) {
				out[fi] = append(out[fi], e)
			}
		}
	}
	return out
}

// Want asks for exactly these chunks besides those of chosen files.
func (j *Journal) Want(chunks []int) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	extra, size := map[int]bool{}, int64(0)
	for _, c := range chunks {
		if c >= 0 && c < len(j.m.Chunks) && !extra[c] {
			extra[c] = true
			size += int64(j.m.Chunks[c].Size)
		}
	}
	if maps.Equal(extra, j.extra) {
		return nil
	}
	j.extra, j.meta.Extra = extra, size
	return j.saveMeta()
}

// ChunksIn returns the chunks holding a range of file fi.
func (j *Journal) ChunksIn(fi int, r zipview.Range) []int {
	f := j.m.Files[fi]
	last := f.FirstChunk + f.ChunkCount
	// The last chunk starting at or before the range.
	c := f.FirstChunk + max(0, sort.Search(f.ChunkCount, func(k int) bool { return j.offset[f.FirstChunk+k] > r.Off })-1)
	var out []int
	for ; c < last && j.offset[c] < r.Off+r.Len; c++ {
		out = append(out, c)
	}
	return out
}

// Reader reads file fi as far as it has arrived: zipview.ErrMissing where it
// hasn't. It is for one goroutine.
func (j *Journal) Reader(fi int) io.ReaderAt { return &fileReader{j: j, fi: fi, last: -1} }

type fileReader struct {
	j    *Journal
	fi   int
	last int // the chunk in buf
	buf  []byte
}

// Has implements zipview.Has.
func (r *fileReader) Has(rg zipview.Range) bool {
	return !slices.ContainsFunc(r.j.ChunksIn(r.fi, rg), func(c int) bool { return !r.j.Have(c) })
}

func (r *fileReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("journal: negative offset")
	}
	rg := zipview.Range{Off: off, Len: int64(len(p))}
	if off >= r.j.m.Files[r.fi].Size {
		return 0, io.EOF
	}
	if !r.Has(rg) {
		return 0, zipview.ErrMissing
	}
	n := 0
	for _, c := range r.j.ChunksIn(r.fi, rg) {
		if c != r.last {
			b, err := r.j.ReadChunk(c)
			if err != nil {
				return n, err
			}
			r.last, r.buf = c, b
		}
		n += copy(p[n:], r.buf[off+int64(n)-r.j.offset[c]:])
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// Unpack saves what write writes as name in the folder of the ZIP file fi,
// and notes that entry is taken.
func (j *Journal) Unpack(fi, entry int, name string, modified time.Time, policy Collision, write func(io.Writer) error) (string, error) {
	tmp := path.Join(PartDir, j.sid+".unpack") // no session ID has a dot
	f, err := j.dest.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return "", errors.Join(err, j.dest.Remove(tmp))
	}
	if runtime.GOOS != "android" { // see finish
		if err := j.dest.Chmod(tmp, 0o644); err != nil && runtime.GOOS != "windows" {
			return "", err
		}
		if !modified.IsZero() {
			if err := j.dest.Chtimes(tmp, modified, modified); err != nil {
				return "", err
			}
		}
	}
	j.mu.Lock()
	names, zip := j.meta.Names, j.m.Files[fi].Path
	j.mu.Unlock()
	folder := zipview.Folder(names.Apply(zip))
	name = strings.SplitN(names.Apply(zip+"/"+name), "/", strings.Count(zip, "/")+2)[strings.Count(zip, "/")+1]
	if st, err := j.dest.Lstat(folder); err == nil && !st.IsDir() {
		folder = freeName(j.dest, folder)
	}
	final, err := j.place(tmp, path.Join(folder, name), policy)
	if err != nil {
		return "", errors.Join(err, ignoreGone(j.dest.Remove(tmp)))
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.meta.Unpacked == nil {
		j.meta.Unpacked = map[int][]int{}
	}
	j.meta.Unpacked[fi] = append(j.meta.Unpacked[fi], entry)
	return final, nil // recorded on disk by EndZip
}

func ignoreGone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// EndZip records what was unpacked from the ZIP file fi and gives up on the
// entries that weren't. With whole, nothing of it is left to take.
func (j *Journal) EndZip(fi int, whole bool) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.meta.Zips, fi)
	if whole {
		if j.meta.Placed == nil {
			j.meta.Placed = map[int]string{}
		}
		j.meta.Placed[fi] = ""
	}
	return j.saveMeta()
}

// TakenFrom lists the entries already unpacked from the ZIP file fi.
func (j *Journal) TakenFrom(fi int) []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.meta.Unpacked[fi])
}

func listName(fi int) string { return fmt.Sprintf("zip-%d.json", fi) }

// SaveList keeps the list of contents of the ZIP file fi, so that it can be
// shown again without fetching it.
func (j *Journal) SaveList(fi int, entries []zipview.Entry) error {
	b, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(j.dir, listName(fi)), b)
}

// LoadList returns a saved list of contents and which entries were unpacked.
func LoadList(state, sid string, fi int) (entries []zipview.Entry, taken []int, err error) {
	if !sidRE.MatchString(sid) {
		return nil, nil, fmt.Errorf("journal: unsafe session id %q", sid)
	}
	dir := filepath.Join(sessionsDir(state), sid)
	b, err := os.ReadFile(filepath.Join(dir, listName(fi)))
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, nil, err
	}
	var mt meta
	if b, err = os.ReadFile(filepath.Join(dir, "meta.json")); err != nil {
		return nil, nil, err
	}
	err = json.Unmarshal(b, &mt)
	return entries, mt.Unpacked[fi], err
}
