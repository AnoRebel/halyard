// Package journal persists a receiving session so it survives pause, crash,
// and restart, and finalizes it atomically.
//
// Layout:
//
//	<state>/sessions/<sid>/manifest.json   the session manifest
//	<state>/sessions/<sid>/meta.json       destination directory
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
}

func sessionsDir(state string) string { return filepath.Join(state, "sessions") }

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
	mt, _ := json.Marshal(meta{Dest: dest})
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
	j.have = bf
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
		fileOf: make([]int, len(m.Chunks)), offset: make([]int64, len(m.Chunks))}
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

// Missing lists chunks not yet stored.
func (j *Journal) Missing() []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []int
	for i := range j.m.Chunks {
		if j.have[i/8]&(1<<(i%8)) == 0 {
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
	if err := os.RemoveAll(filepath.Join(j.destDir, PartDir, j.sid)); err != nil {
		return err
	}
	removeIfEmpty(filepath.Join(j.destDir, PartDir))
	return os.RemoveAll(j.dir)
}

// Finalize verifies every chunk on disk and the Merkle root, then moves files
// into place. It returns the final relative paths (empty for skipped files).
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
	for k, f := range j.files {
		f.Close()
		delete(j.files, k)
	}
	j.mu.Unlock()

	out := make([]string, len(j.m.Files))
	for fi, f := range j.m.Files {
		if f.Type == "dir" {
			if err := j.dest.MkdirAll(f.Path, 0o755); err != nil {
				return nil, err
			}
			out[fi] = f.Path
			continue
		}
		part := j.partPath(fi)
		if f.ChunkCount == 0 { // empty file
			if err := j.dest.MkdirAll(path.Dir(part), 0o700); err != nil {
				return nil, err
			}
			if err := j.dest.WriteFile(part, nil, 0o600); err != nil {
				return nil, err
			}
		}
		// Not on Android: its shared storage has no modes, and Root.Chmod uses
		// fchmodat2, for which older versions kill the app (seccomp, SIGSYS).
		if runtime.GOOS != "android" {
			if err := j.dest.Chmod(part, os.FileMode(f.Mode&0o777)|0o200); err != nil && runtime.GOOS != "windows" {
				return nil, err
			}
		}
		mt := time.Unix(0, f.MTime)
		if err := j.dest.Chtimes(part, mt, mt); err != nil && runtime.GOOS != "android" {
			return nil, err
		}
		final, err := j.place(part, f.Path, policy)
		if err != nil {
			return nil, err
		}
		out[fi] = final
	}
	if err := j.Discard(); err != nil {
		return out, err
	}
	return out, nil
}

func (j *Journal) verifyOnDisk() error {
	buf := make([]byte, 0, j.m.Chunking.Max)
	for fi, f := range j.m.Files {
		if f.Type != "file" || f.ChunkCount == 0 {
			continue
		}
		fh, err := j.dest.Open(j.partPath(fi))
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

// Progress reads a journaled session without opening its destination:
// the manifest and how many bytes are stored.
func Progress(state, sid string) (*manifest.Manifest, int64, error) {
	if !sidRE.MatchString(sid) {
		return nil, 0, fmt.Errorf("journal: unsafe session id %q", sid)
	}
	dir := filepath.Join(sessionsDir(state), sid)
	mb, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, 0, err
	}
	m, err := manifest.Decode(mb)
	if err != nil {
		return nil, 0, err
	}
	bf, err := os.ReadFile(filepath.Join(dir, "chunks.bitfield"))
	if err != nil {
		return nil, 0, err
	}
	var have int64
	for i, c := range m.Chunks {
		if i/8 < len(bf) && bf[i/8]&(1<<(i%8)) != 0 {
			have += int64(c.Size)
		}
	}
	return m, have, nil
}
