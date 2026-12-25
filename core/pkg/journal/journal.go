// Package journal persists a receiving session so it survives pause, crash,
// and restart, and finalizes it atomically.
//
// Layout:
//
//	<state>/sessions/<sid>/manifest.json   the session manifest
//	<state>/sessions/<sid>/meta.json       destination directory, chosen and saved files
//	<state>/sessions/<sid>/chunks.bitfield bit i set = chunk i stored and verified
//	<dest>/.halyard-part/<sid>/<path>      partial file data
//
// Partial data lives inside the destination so finalizing is a same-
// filesystem rename. All destination access goes through os.Root, so
// symlinks cannot redirect writes outside it.
package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/atomicfile"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/merkle"
)

// PartDir is the directory inside a destination that holds partial data.
const PartDir = manifest.PartDir

// Collision policies for an existing destination file.
type Collision string

const (
	CollisionRename    Collision = "rename" // default: "name (1).ext"
	CollisionOverwrite Collision = "overwrite"
	CollisionSkip      Collision = "skip"
)

var (
	ErrIncomplete = errors.New("journal: session incomplete")
	ErrBadChunk   = errors.New("journal: chunk does not match manifest")
	sidRE         = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type meta struct {
	Dest string `json:"dest"`
	// Chosen are the files to receive (indexes in the manifest); nil: all.
	Chosen []int `json:"chosen"`
	// Placed are the files already in the destination, and where; the path
	// is empty for one skipped because it existed.
	Placed map[int]string `json:"placed,omitempty"`
	// Zips are entries to take out of ZIP files, by file; Unpacked are the
	// ones that were. Extra is the size of the chunks that takes.
	Zips     map[int][]int `json:"zips,omitempty"`
	Unpacked map[int][]int `json:"unpacked,omitempty"`
	Extra    int64         `json:"extra,omitempty"`
	// Names are new names for files and folders.
	Names manifest.Names `json:"names,omitempty"`
	// Undecided: only looked into so far, nobody accepted the transfer.
	Undecided bool `json:"undecided,omitempty"`
}

// Journal is one receiving session's persistent state.
type Journal struct {
	mu      sync.Mutex
	saving  sync.Mutex // one Checkpoint at a time; taken before mu
	dir     string
	sid     string
	dest    *os.Root
	destDir string
	m       *manifest.Manifest
	have    []byte
	fileOf  []int   // chunk -> file index
	offset  []int64 // chunk -> offset within its file
	files   map[int]*os.File
	meta    meta
	extra   map[int]bool    // chunks wanted besides those of chosen files
	placed  map[string]bool // where files were saved just now, in lower case
}

func sessionsDir(state string) string { return filepath.Join(state, "sessions") }

// File is a file kept with a session's journal and deleted with it. sid must
// be valid.
func File(state, sid, name string) string { return filepath.Join(sessionsDir(state), sid, name) }

// Create starts a journal for manifest m, receiving into dest.
func Create(state, dest string, m *manifest.Manifest) (*Journal, error) {
	if !sidRE.MatchString(m.SessionID) {
		return nil, fmt.Errorf("journal: unsafe session id %q", m.SessionID)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	dest, err := filepath.Abs(dest)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(sessionsDir(state), m.SessionID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	mb, err := manifest.Encode(m)
	if err != nil {
		return nil, err
	}
	mt, err := json.Marshal(meta{Dest: dest})
	if err != nil {
		return nil, err
	}
	for name, b := range map[string][]byte{
		"manifest.json":   mb,
		"meta.json":       mt,
		"chunks.bitfield": make([]byte, (len(m.Chunks)+7)/8),
	} {
		if err := atomicfile.Write(filepath.Join(dir, name), b); err != nil {
			return nil, err
		}
	}
	return open(dir, dest, m)
}

// Open reloads an existing journal (resume after pause or restart).
func Open(state, sid string) (*Journal, error) {
	if !sidRE.MatchString(sid) {
		return nil, fmt.Errorf("journal: unsafe session id %q", sid)
	}
	dir := filepath.Join(sessionsDir(state), sid)
	mb, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	m, err := manifest.Decode(mb)
	if err != nil {
		return nil, err
	}
	var mt meta
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &mt); err != nil {
		return nil, err
	}
	j, err := open(dir, mt.Dest, m)
	if err != nil {
		return nil, err
	}
	bf, err := os.ReadFile(filepath.Join(dir, "chunks.bitfield"))
	if err != nil {
		return nil, err
	}
	if len(bf) != len(j.have) {
		return nil, errors.New("journal: bitfield size mismatch")
	}
	j.have, j.meta = bf, mt
	return j, nil
}

// List returns the IDs of journaled (incomplete) sessions.
func List(state string) ([]string, error) {
	ents, err := os.ReadDir(sessionsDir(state))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && sidRE.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

func open(dir, dest string, m *manifest.Manifest) (*Journal, error) {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return nil, err
	}
	if err := root.MkdirAll(path.Join(PartDir, m.SessionID), 0o700); err != nil {
		root.Close()
		return nil, err
	}
	j := &Journal{dir: dir, sid: m.SessionID, dest: root, destDir: dest, m: m,
		have: make([]byte, (len(m.Chunks)+7)/8), files: map[int]*os.File{},
		fileOf: make([]int, len(m.Chunks)), offset: make([]int64, len(m.Chunks)), meta: meta{Dest: dest}}
	for fi, f := range m.Files {
		var off int64
		for c := f.FirstChunk; c < f.FirstChunk+f.ChunkCount; c++ {
			j.fileOf[c], j.offset[c] = fi, off
			off += int64(m.Chunks[c].Size)
		}
	}
	return j, nil
}

// Dest is the absolute folder the session receives into.
func (j *Journal) Dest() string { return j.destDir }

// Manifest returns the session manifest.
func (j *Journal) Manifest() *manifest.Manifest { return j.m }

// Have reports whether chunk i is stored and verified.
func (j *Journal) Have(i int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.have[i/8]&(1<<(i%8)) != 0
}

// Choose says which files to receive, as indexes in the manifest. The
// others stay out until a later Choose. Files already saved stay saved. zips
// are entries to take out of ZIP files, by file.
func (j *Journal) Choose(files []int, zips map[int][]int) error {
	chosen := make([]int, 0, len(files))
	for _, fi := range files {
		if fi < 0 || fi >= len(j.m.Files) {
			return fmt.Errorf("journal: the transfer has no file %d", fi)
		}
		if j.m.Files[fi].Type != "dir" {
			chosen = append(chosen, fi)
		}
	}
	slices.Sort(chosen)
	zips = maps.Clone(zips)
	for fi, entries := range zips {
		if fi < 0 || fi >= len(j.m.Files) || j.m.Files[fi].Type == "dir" {
			return fmt.Errorf("journal: the transfer has no file %d", fi)
		}
		if len(entries) == 0 || slices.Contains(chosen, fi) { // whole anyway
			delete(zips, fi)
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.meta.Chosen, j.meta.Zips = slices.Compact(chosen), zips
	return j.saveMeta()
}

// Rename has files and folders that aren't saved yet saved under new names.
// Earlier ones stay, unless names has others for them.
func (j *Journal) Rename(names manifest.Names) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	all := j.meta.Names.With(names)
	if err := all.Check(j.m.Files); err != nil {
		return err
	}
	j.meta.Names = all
	return j.saveMeta()
}

// SetUndecided notes whether the transfer still has to be accepted.
func (j *Journal) SetUndecided(v bool) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.meta.Undecided == v {
		return nil
	}
	j.meta.Undecided = v
	return j.saveMeta()
}

func (j *Journal) saveMeta() error {
	b, err := json.Marshal(j.meta)
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(j.dir, "meta.json"), b)
}

// Chosen are the files to receive; nil means all of them.
func (j *Journal) Chosen() []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.meta.Chosen)
}

// wanted says whether file fi is still to be received. j.mu is held.
func (j *Journal) wanted(fi int) bool {
	if _, ok := j.meta.Placed[fi]; ok {
		return false
	}
	if j.meta.Chosen == nil {
		return true
	}
	_, ok := slices.BinarySearch(j.meta.Chosen, fi)
	return ok
}

// Wanted is the size of all chosen files, saved ones included.
func (j *Journal) Wanted() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	var n int64
	for fi, f := range j.m.Files {
		if _, ok := j.meta.Placed[fi]; ok || j.wanted(fi) {
			n += f.Size
		}
	}
	return n + j.meta.Extra
}

// Due lists the chosen files that are not saved yet, and the size of them
// and of what is taken out of ZIP files.
func (j *Journal) Due() (files []int, size int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for fi, f := range j.m.Files {
		if f.Type != "dir" && j.wanted(fi) {
			files, size = append(files, fi), size+f.Size
		}
	}
	return files, size + j.meta.Extra
}

// Left lists the files that are not in the destination (yet).
func (j *Journal) Left() []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.meta.left(j.m)
}

func (mt meta) left(m *manifest.Manifest) []int {
	var out []int
	for fi, f := range m.Files {
		if _, ok := mt.Placed[fi]; !ok && f.Type != "dir" {
			out = append(out, fi)
		}
	}
	return out
}

// Missing lists the chunks of chosen files that are not yet stored.
func (j *Journal) Missing() []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []int
	for i := range j.m.Chunks {
		if j.have[i/8]&(1<<(i%8)) == 0 && (j.extra[i] || j.wanted(j.fileOf[i])) {
			out = append(out, i)
		}
	}
	return out
}

// Bitfield returns a copy of the have-bitfield (for NeedChunks messages).
func (j *Journal) Bitfield() []byte {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]byte(nil), j.have...)
}

func (j *Journal) partPath(fi int) string {
	return path.Join(PartDir, j.sid, j.m.Files[fi].Path)
}

func (j *Journal) file(fi int) (*os.File, error) {
	if f := j.files[fi]; f != nil {
		return f, nil
	}
	p := j.partPath(fi)
	if err := j.dest.MkdirAll(path.Dir(p), 0o700); err != nil {
		return nil, err
	}
	f, err := j.dest.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	j.files[fi] = f
	return f, nil
}

// WriteChunk stores chunk i after checking it against the manifest hash.
// It is durable only after the next Checkpoint.
func (j *Journal) WriteChunk(i int, raw []byte) error {
	if i < 0 || i >= len(j.m.Chunks) {
		return ErrBadChunk
	}
	c := j.m.Chunks[i]
	if len(raw) != c.Size || !bytes.Equal(merkle.HashChunk(raw), c.Hash) {
		return ErrBadChunk
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := j.file(j.fileOf[i])
	if err != nil {
		return err
	}
	if _, err := f.WriteAt(raw, j.offset[i]); err != nil {
		return err
	}
	j.have[i/8] |= 1 << (i % 8)
	return nil
}

// Checkpoint makes written chunks durable: data is synced before the
// bitfield that claims it, so a crash can lose progress but never claim
// data that is not on disk. Chunks can be written meanwhile; they count from
// the next Checkpoint on.
func (j *Journal) Checkpoint() error {
	j.saving.Lock()
	defer j.saving.Unlock()
	j.mu.Lock()
	have, files := slices.Clone(j.have), slices.Collect(maps.Values(j.files))
	j.mu.Unlock()
	for _, f := range files {
		if err := f.Sync(); err != nil {
			return err
		}
	}
	return atomicfile.Write(filepath.Join(j.dir, "chunks.bitfield"), have)
}

// Close releases open files without deleting anything (pause/cancel keep
// the session resumable).
func (j *Journal) Close() error {
	j.saving.Lock() // a Checkpoint uses the files
	defer j.saving.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	for k, f := range j.files {
		f.Close()
		delete(j.files, k)
	}
	return j.dest.Close()
}

// Discard deletes the journal and partial data.
func (j *Journal) Discard() error {
	j.Close()
	return j.discard()
}

func (j *Journal) discard() error {
	if err := j.removeParts(); err != nil {
		return err
	}
	return os.RemoveAll(j.dir)
}

// Finalize verifies the chosen files on disk and the Merkle root, then moves
// them into place. It returns the final path of each file in the manifest,
// relative to the destination: empty for skipped ones, those left out, and
// those saved earlier. The
// journal is done and deleted once no file is left out.
func (j *Journal) Finalize(policy Collision) ([]string, error) {
	if len(j.Missing()) > 0 {
		return nil, ErrIncomplete
	}
	if err := j.Checkpoint(); err != nil {
		return nil, err
	}
	if err := j.verifyOnDisk(); err != nil {
		return nil, err
	}
	hashes := make([][]byte, len(j.m.Chunks))
	for i, c := range j.m.Chunks {
		hashes[i] = c.Hash
	}
	if len(hashes) > 0 {
		if err := merkle.Verify(hashes, j.m.MerkleRoot); err != nil {
			return nil, err
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for k, f := range j.files {
		f.Close()
		delete(j.files, k)
	}
	if j.meta.Placed == nil {
		j.meta.Placed = map[int]string{}
	}
	out := make([]string, len(j.m.Files))
	for fi, f := range j.m.Files {
		if f.Type == "dir" || !j.wanted(fi) {
			continue
		}
		final, err := j.finish(fi, policy)
		if err != nil {
			return nil, errors.Join(err, j.saveMeta()) // the ones before are in place
		}
		j.meta.Placed[fi], out[fi] = final, final
	}
	if len(j.meta.left(j.m)) > 0 {
		j.extra, j.meta.Extra = nil, 0
		if err := j.saveMeta(); err != nil {
			return out, err
		}
		return out, j.dropData()
	}
	for fi, f := range j.m.Files {
		if f.Type == "dir" { // the empty ones, too, once everything is there
			out[fi] = j.meta.Names.Apply(f.Path)
			if err := j.dest.MkdirAll(out[fi], 0o755); err != nil {
				return nil, err
			}
		}
	}
	return out, j.discard()
}

// finish moves the complete file fi into place.
func (j *Journal) finish(fi int, policy Collision) (string, error) {
	f, part := j.m.Files[fi], j.partPath(fi)
	if f.ChunkCount == 0 { // empty file
		if err := j.dest.MkdirAll(path.Dir(part), 0o700); err != nil {
			return "", err
		}
		if err := j.dest.WriteFile(part, nil, 0o600); err != nil {
			return "", err
		}
	}
	// Not on Android: its shared storage has no modes, and Root.Chmod uses
	// fchmodat2, for which older versions kill the app (seccomp, SIGSYS).
	if runtime.GOOS != "android" {
		if err := j.dest.Chmod(part, os.FileMode(f.Mode&0o777)|0o200); err != nil && runtime.GOOS != "windows" {
			return "", err
		}
	}
	mt := time.Unix(0, f.MTime)
	if err := j.dest.Chtimes(part, mt, mt); err != nil && runtime.GOOS != "android" {
		return "", err
	}
	return j.place(part, j.meta.Names.Apply(f.Path), policy)
}

// dropData deletes the partial data of files that were left out, so that
// nothing of them stays in the destination. j.mu is held.
func (j *Journal) dropData() error {
	for i := range j.m.Chunks {
		if _, ok := j.meta.Placed[j.fileOf[i]]; !ok {
			j.have[i/8] &^= 1 << (i % 8)
		}
	}
	if err := atomicfile.Write(filepath.Join(j.dir, "chunks.bitfield"), j.have); err != nil {
		return err
	}
	return j.removeParts()
}

func (j *Journal) removeParts() error {
	if err := os.RemoveAll(filepath.Join(j.destDir, PartDir, j.sid)); err != nil {
		return err
	}
	removeIfEmpty(filepath.Join(j.destDir, PartDir))
	return nil
}

func (j *Journal) verifyOnDisk() error {
	buf := make([]byte, 0, j.m.Chunking.Max)
	for fi, f := range j.m.Files {
		j.mu.Lock()
		wanted := j.wanted(fi)
		j.mu.Unlock()
		if f.Type != "file" || f.ChunkCount == 0 || !wanted {
			continue
		}
		fh, err := j.dest.Open(j.partPath(fi))
		if errors.Is(err, os.ErrNotExist) { // deleted, or the program stopped while saving
			j.mu.Lock()
			for c := f.FirstChunk; c < f.FirstChunk+f.ChunkCount; c++ {
				j.have[c/8] &^= 1 << (c % 8)
			}
			j.mu.Unlock()
			j.Checkpoint()
			return fmt.Errorf("%w: the data of %s is gone", ErrIncomplete, f.Path)
		}
		if err != nil {
			return err
		}
		for c := f.FirstChunk; c < f.FirstChunk+f.ChunkCount; c++ {
			b := buf[:j.m.Chunks[c].Size]
			if _, err := io.ReadFull(fh, b); err != nil || !bytes.Equal(merkle.HashChunk(b), j.m.Chunks[c].Hash) {
				fh.Close()
				j.mu.Lock()
				j.have[c/8] &^= 1 << (c % 8) // re-fetch it
				j.mu.Unlock()
				j.Checkpoint()
				return fmt.Errorf("%w: chunk %d corrupt on disk", ErrIncomplete, c)
			}
		}
		fh.Close()
	}
	return nil
}

func (j *Journal) place(part, want string, policy Collision) (string, error) {
	if err := j.dest.MkdirAll(path.Dir(want), 0o755); err != nil {
		return "", err
	}
	final := want
	if _, err := j.dest.Lstat(want); err == nil {
		if j.placed[strings.ToLower(want)] {
			policy = CollisionRename // two files of this transfer, renamed alike: keep both
		}
		switch policy {
		case CollisionSkip:
			return "", j.dest.Remove(part)
		case CollisionOverwrite:
		default:
			final = freeName(j.dest, want)
		}
	}
	if err := j.dest.Rename(part, final); err != nil {
		return "", err
	}
	if d, err := j.dest.Open(path.Dir(final)); err == nil {
		d.Sync() // persist the rename; unsupported on some platforms
		d.Close()
	}
	if j.placed == nil {
		j.placed = map[string]bool{}
	}
	j.placed[strings.ToLower(final)] = true
	return final, nil
}

func freeName(root *os.Root, p string) string {
	dir, base := path.Split(p)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; ; n++ {
		c := dir + fmt.Sprintf("%s (%d)%s", stem, n, ext)
		if _, err := root.Lstat(c); errors.Is(err, os.ErrNotExist) {
			return c
		}
	}
}

func removeIfEmpty(dir string) {
	if ents, err := os.ReadDir(dir); err == nil && len(ents) == 0 {
		os.Remove(dir)
	}
}

// ReadChunk returns stored chunk i, verified against its hash (used when
// seeding to other recipients).
func (j *Journal) ReadChunk(i int) ([]byte, error) {
	if i < 0 || i >= len(j.m.Chunks) || !j.Have(i) {
		return nil, ErrBadChunk
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, ok := j.meta.Placed[j.fileOf[i]]; ok {
		return nil, ErrBadChunk // moved to the destination: no longer ours to read
	}
	f, err := j.file(j.fileOf[i])
	if err != nil {
		return nil, err
	}
	c := j.m.Chunks[i]
	b := make([]byte, c.Size)
	if _, err := f.ReadAt(b, j.offset[i]); err != nil {
		return nil, err
	}
	if !bytes.Equal(merkle.HashChunk(b), c.Hash) {
		return nil, ErrBadChunk
	}
	return b, nil
}

// Saved is what a journaled session holds, without opening its destination.
type Saved struct {
	Manifest  *manifest.Manifest
	Dest      string
	Bytes     int64          // stored, saved files included
	Wanted    int64          // size of the chosen files, saved ones included
	Left      []int          // files not in the destination
	Names     manifest.Names // new names given to files and folders
	Undecided bool           // nobody accepted the transfer yet
	Chose     bool           // some files were chosen, not all
	Partial   bool           // every chosen file is saved, others were left out
	Changed   time.Time      // when files were last chosen or saved
}

// Load reads what a journaled session holds.
func Load(state, sid string) (*Saved, error) {
	if !sidRE.MatchString(sid) {
		return nil, fmt.Errorf("journal: unsafe session id %q", sid)
	}
	dir := filepath.Join(sessionsDir(state), sid)
	mb, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	m, err := manifest.Decode(mb)
	if err != nil {
		return nil, err
	}
	bf, err := os.ReadFile(filepath.Join(dir, "chunks.bitfield"))
	if err != nil {
		return nil, err
	}
	var mt meta
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &mt); err != nil {
		return nil, err
	}
	s := &Saved{Manifest: m, Dest: mt.Dest, Left: mt.left(m), Chose: mt.Chosen != nil, Names: mt.Names, Undecided: mt.Undecided}
	if fi, err := os.Stat(filepath.Join(dir, "meta.json")); err == nil {
		s.Changed = fi.ModTime()
	}
	for i, c := range m.Chunks {
		if i/8 < len(bf) && bf[i/8]&(1<<(i%8)) != 0 {
			s.Bytes += int64(c.Size)
		}
	}
	j := Journal{m: m, meta: mt}
	s.Wanted = j.Wanted()
	s.Partial = s.Chose && len(s.Left) > 0 && !slices.ContainsFunc(s.Left, j.wanted) && len(mt.pendingZips()) == 0
	return s, nil
}

// Discard deletes a journaled session and its partial data.
func Discard(state, sid string) error {
	j, err := Open(state, sid)
	if err != nil {
		return err
	}
	return j.Discard()
}
