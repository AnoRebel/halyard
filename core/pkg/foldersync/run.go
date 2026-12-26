package foldersync

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
)

// Wire messages on a sync connection, before and after the file
// operations (remotefs requests with grant = the pair ID).
type helloMsg struct {
	Pair   string `json:"pair"`
	Policy string `json:"policy"`
	// Filters: this device honours the other's filters. Versions up
	// to 0.2.0 don't, and take what the other leaves out for deleted.
	Filters bool `json:"filters"`
}

type indexMsg struct {
	Policy string `json:"policy"`
	Index  Index  `json:"index"` // chunks left out: each read sends its own
	// The answering device's filters: neither side syncs what the other
	// leaves out.
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
	Skip    []string `json:"skip,omitempty"`
}

type commitMsg struct {
	Base Base `json:"base"`
}

// ErrPolicy: the two sides' conflict policies would pick different winners.
var ErrPolicy = errors.New("the two devices' conflict policies disagree (prefer-local on one side needs prefer-remote on the other)")

// ErrOldVersion: the device that opened the sync would delete its copy of
// what this one leaves out.
var ErrOldVersion = errors.New("some folders are left out of this sync: update Halyard on both devices first")

// ErrDisabled: the other device's side of the pair is turned off.
var ErrDisabled = errors.New("sync is turned off for this pair on the other device")

func stripChunks(ix Index) Index {
	out := make(Index, len(ix))
	for k, e := range ix {
		e.Chunks = nil
		out[k] = e
	}
	return out
}

// chunkSource returns chunks the folder already has, by hash, from the
// index: a moved or copied file is rebuilt from them instead of sent.
func chunkSource(root string, ix Index) func([]byte) []byte {
	type at struct {
		path string
		off  int64
		size int
	}
	m := map[string]at{}
	for _, e := range ix {
		var off int64
		for _, c := range e.Chunks {
			m[string(c.Hash)] = at{e.Path, off, c.Size}
			off += int64(c.Size)
		}
	}
	return func(h []byte) []byte {
		a, ok := m[string(h)]
		if !ok {
			return nil
		}
		f, err := os.Open(filepath.Join(root, filepath.FromSlash(a.path)))
		if err != nil {
			return nil
		}
		defer f.Close()
		b := make([]byte, a.size)
		if _, err := f.ReadAt(b, a.off); err != nil {
			return nil
		}
		return b // the caller checks the hash
	}
}

// Server is the answering side of a sync connection for pair p (whose
// device opened it): the remote folder operations, rooted at p's folder,
// plus the sync and commit messages. Every request reads the pair again: a
// pair turned off or removed refuses them, and only paths its filters sync
// can be reached.
func (s *Store) Server(p Pair) *remotefs.Server {
	var mu sync.Mutex
	local := func([]byte) []byte { return nil }
	cur, synced := p, false
	current := func() (Pair, error) {
		q, err := s.Get(p.ID)
		if err != nil || q.Peer != p.Peer { // removed, or added again for another device
			return Pair{}, remotefs.ErrDenied
		}
		if !q.Enabled {
			return Pair{}, ErrDisabled
		}
		mu.Lock()
		cur = q
		mu.Unlock()
		return q, nil
	}
	return &remotefs.Server{
		Params: p.Chunking,
		Roots: func() ([]remotefs.Root, error) {
			q, err := current()
			if err != nil {
				return nil, err
			}
			return []remotefs.Root{{Grant: q.ID, Name: filepath.Base(q.Root), Write: true}}, nil
		},
		Open: func(grant string, _ bool) (*remotefs.Dir, error) {
			if grant != p.ID {
				return nil, remotefs.ErrDenied
			}
			q, err := current()
			if err != nil {
				return nil, err
			}
			return remotefs.OpenDir(q.Root)
		},
		Allow: func(rel string, dir bool) bool {
			mu.Lock()
			defer mu.Unlock()
			return rel == "" || cur.Wanted(rel, dir)
		},
		Local: func(h []byte) []byte {
			mu.Lock()
			defer mu.Unlock()
			return local(h)
		},
		Custom: func(kind string, extra json.RawMessage) (any, error) {
			cur, err := current()
			if err != nil {
				return nil, err
			}
			switch kind {
			case "sync":
				var h helloMsg
				if json.Unmarshal(extra, &h) != nil || h.Pair != p.ID {
					return nil, remotefs.ErrInvalid
				}
				if !Compatible(cur.Policy, h.Policy) {
					return nil, ErrPolicy
				}
				if !h.Filters && len(cur.Include)+len(cur.Exclude)+len(cur.Skip) > 0 {
					return nil, ErrOldVersion
				}
				prev, err := s.LoadIndex(p.ID)
				if err != nil {
					return nil, err
				}
				ix, err := Scan(cur, prev, time.Now())
				if err != nil {
					return nil, err
				}
				if err := s.SaveIndex(p.ID, ix); err != nil {
					return nil, err
				}
				mu.Lock()
				local = chunkSource(cur.Root, ix)
				synced = true
				mu.Unlock()
				return indexMsg{Policy: cur.Policy, Index: stripChunks(ix), Include: cur.Include, Exclude: cur.Exclude, Skip: cur.Skip}, nil
			case "commit":
				var c commitMsg
				if json.Unmarshal(extra, &c) != nil || c.Base == nil {
					return nil, remotefs.ErrInvalid
				}
				mu.Lock()
				ok := synced
				mu.Unlock()
				if !ok { // the sync message checked the policies first
					return nil, remotefs.ErrInvalid
				}
				prev, _ := s.LoadIndex(p.ID)
				return struct{}{}, s.settle(p.ID, c.Base, prev)
			}
			return nil, remotefs.ErrInvalid
		},
	}
}

// settle records what both devices agreed on, under the pair's filters as
// they are now (they may have changed during the run).
func (s *Store) settle(id string, base Base, prev Index) error {
	s.state.Lock()
	defer s.state.Unlock()
	p, err := s.Get(id)
	if err != nil {
		return err
	}
	base = p.agreed(base)
	if err := s.SaveBase(id, base); err != nil {
		return err
	}
	ix, err := Scan(p, prev, time.Now())
	if err != nil {
		return err
	}
	ix.Prune(base)
	return s.SaveIndex(id, ix)
}

// dropSkipped takes out of a run every path one of the devices leaves out:
// it is neither moved nor deleted, and what was agreed about it is
// forgotten. A path without an entry (a deleted one keeps a tombstone)
// counts as left out too: older versions don't send their filters.
func dropSkipped(p, q Pair, local, remote Index, base Base) {
	skipped := func(k string, dir bool) bool {
		_, l := local[k]
		_, r := remote[k]
		return !p.Wanted(k, dir) || !q.Wanted(k, dir) || base[k] != "" && (!l || !r)
	}
	var out []string
	for _, ix := range []Index{local, remote} {
		for k, e := range ix {
			if skipped(k, e.Type == "dir") {
				out = append(out, k)
			}
		}
	}
	for k, st := range base {
		if skipped(k, st == "d") {
			out = append(out, k)
		}
	}
	for _, k := range out {
		delete(local, k)
		delete(remote, k)
		delete(base, k)
	}
}

// Options for Run.
type Options struct {
	DryRun bool
	// LocalName and RemoteName name the devices in conflict copies.
	LocalName, RemoteName string
	// OnFile, if set, reports each path as it is done (op is pull, push,
	// delete, remove, conflict) and its error.
	OnFile func(op, path string, err error)
}

// side of a decision.
const (
	fromLocal  = "local"
	fromRemote = "remote"
)

type decision struct {
	path    string
	final   string // agreed state afterwards
	from    string // fromLocal or fromRemote: whose state the other side takes; "" = already equal
	copy    string // keep-both: the loser's version moves here first
	copyOn  string // the side the loser's version is on
	reason  string // conflict: how it was resolved
	conflct bool
}

func conflictName(rel string, when int64, device string) string {
	dir, base := path.Split(rel)
	ext := path.Ext(base)
	if ext == base { // ".bashrc"
		ext = ""
	}
	stamp := time.Unix(0, when).Local().Format("2006-01-02 150405")
	return dir + strings.TrimSuffix(base, ext) + " (conflict " + stamp + " from " + device + ")" + ext
}

// decide works out, for every path, what both sides should end up with.
func decide(p Pair, local, remote Index, base Base, o Options) []decision {
	paths := map[string]bool{}
	for k := range local {
		paths[k] = true
	}
	for k := range remote {
		paths[k] = true
	}
	for k := range base {
		paths[k] = true
	}
	reserved := map[string]bool{}
	taken := func(name string) bool { return paths[name] || reserved[name] }
	var out []decision
	for k := range paths {
		le, re := local[k], remote[k]
		l, r, b := "", "", base[k]
		if _, ok := local[k]; ok {
			l = le.State()
		}
		if _, ok := remote[k]; ok {
			r = re.State()
		}
		d := decision{path: k}
		switch lc, rc := l != b, r != b; {
		case l == r:
			d.final = l
		case lc && !rc:
			d.final, d.from = l, fromLocal
		case rc && !lc:
			d.final, d.from = r, fromRemote
		default:
			d.conflct = true
			winner := ""
			switch p.Policy {
			case PreferLocal:
				winner, d.reason = fromLocal, "kept this device's version"
			case PreferRemote:
				winner, d.reason = fromRemote, "kept the other device's version"
			case Newest:
				winner, d.reason = newer(le, re, l, r), "kept the newest version"
			default: // keep-both
				switch {
				case l == "":
					winner, d.reason = fromRemote, "restored: changed on the other device"
				case r == "":
					winner, d.reason = fromLocal, "restored: changed on this device"
				case l == "d":
					winner = fromLocal
				case r == "d":
					winner = fromRemote
				default:
					winner = newer(le, re, l, r)
				}
				if l != "" && r != "" { // both versions survive
					loser, lent, dev := fromRemote, re, o.RemoteName
					if winner == fromRemote {
						loser, lent, dev = fromLocal, le, o.LocalName
					}
					d.copy, d.copyOn = conflictName(k, lent.When(), dev), loser
					for i := 2; taken(d.copy); i++ {
						d.copy = conflictName(k, lent.When(), fmt.Sprintf("%s %d", dev, i))
					}
					reserved[d.copy] = true
					d.reason = "kept both: the other version is " + path.Base(d.copy)
				}
			}
			d.from = winner
			d.final = l
			if winner == fromRemote {
				d.final = r
			}
		}
		out = append(out, d)
	}
	// A folder stays while anything inside it stays.
	finals := map[string]string{}
	for _, d := range out {
		finals[d.path] = d.final
		if d.copy != "" {
			finals[d.copy] = "x"
		}
	}
	for i, d := range out {
		if d.final != "" || d.path == "" {
			continue
		}
		for q, st := range finals {
			if st != "" && strings.HasPrefix(q, d.path+"/") {
				out[i].final = "d"
				out[i].from = ""
				if local[d.path].State() != "d" {
					out[i].from = fromRemote
				} else if remote[d.path].State() != "d" {
					out[i].from = fromLocal
				}
				break
			}
		}
	}
	return out
}

// newer picks the side with the later time; a tie goes to the larger state,
// so both devices would pick the same.
func newer(le, re Entry, l, r string) string {
	switch c := cmp.Compare(le.When(), re.When()); {
	case c > 0:
		return fromLocal
	case c < 0:
		return fromRemote
	case l > r:
		return fromLocal
	}
	return fromRemote
}

// Run syncs pair p over c (a connection to the other device, opened for
// this pair): exchange indexes, work out every change against the last
// agreed state, move only the chunks the other side lacks, and record the
// new agreed state on both sides. A file that fails is left for the next
// run (listed in Result.Errors); the rest still syncs.
func (s *Store) Run(ctx context.Context, p Pair, c *remotefs.Client, o Options) (Result, error) {
	res := Result{At: time.Now().UTC(), DryRun: o.DryRun}
	prev, err := s.LoadIndex(p.ID)
	if err != nil {
		return res, err
	}
	local, err := Scan(p, prev, time.Now())
	if err != nil {
		return res, err
	}
	if err := s.SaveIndex(p.ID, local); err != nil {
		return res, err
	}
	var im indexMsg
	if err := c.Call("sync", helloMsg{Pair: p.ID, Policy: p.Policy, Filters: true}, &im); err != nil {
		if errors.Is(err, remotefs.ErrDenied) {
			return res, fmt.Errorf("the other device has no sync pair %s with this device (add it there with: halyard sync add --id %s ...)", p.ID, p.ID)
		}
		return res, err
	}
	if !Compatible(p.Policy, im.Policy) {
		return res, ErrPolicy
	}
	remote := im.Index
	if err := s.saveThere(p.ID, remote); err != nil {
		return res, err
	}
	base, err := s.LoadBase(p.ID)
	if err != nil {
		return res, err
	}
	dropSkipped(p, Pair{Include: im.Include, Exclude: im.Exclude, Skip: im.Skip}, local, remote, base)
	ds := decide(p, local, remote, base, o)
	newBase := Base{}
	for k, v := range base {
		newBase[k] = v
	}
	errChanged := errors.New("changed during the sync; next run")
	var broken error // the connection failed: stop, the base stays
	note := func(op, path string, err error) {
		if err != nil && broken == nil && !remotefs.Coded(err) && !errors.Is(err, errChanged) && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, remotefs.ErrDenied) {
			broken = err
		}
		if err != nil {
			res.Errors = append(res.Errors, path+": "+err.Error())
		}
		if o.OnFile != nil {
			o.OnFile(op, path, err)
		}
	}
	for _, d := range ds {
		if d.conflct {
			res.Conflicts = append(res.Conflicts, d.path)
			res.Resolved = append(res.Resolved, d.path+": "+d.reason)
		}
	}
	if o.DryRun {
		for _, d := range ds {
			switch {
			case d.from == "":
			case d.final == "" && d.from == fromLocal:
				res.Removed = append(res.Removed, d.path)
			case d.final == "":
				res.Deleted = append(res.Deleted, d.path)
			case d.from == fromLocal:
				res.Pushed = append(res.Pushed, d.path)
			default:
				res.Pulled = append(res.Pulled, d.path)
			}
		}
		sortResult(&res)
		return res, nil
	}

	dir, err := remotefs.OpenDir(p.Root)
	if err != nil {
		return res, err
	}
	defer dir.Close()
	c.Local = chunkSource(p.Root, local)

	// unchangedHere: a local path still is what the scan saw (it may have
	// changed since; then it's left for the next run).
	unchangedHere := func(k string) bool {
		e, ok := local[k]
		fi, err := os.Lstat(filepath.Join(p.Root, filepath.FromSlash(k)))
		switch {
		case !ok || e.Deleted:
			return errors.Is(err, os.ErrNotExist)
		case err != nil:
			return false
		case e.Type == "dir":
			return fi.IsDir()
		}
		return fi.Mode().IsRegular() && fi.Size() == e.Size && fi.ModTime().UnixNano() == e.MTime
	}
	unchangedThere := func(k string) bool {
		e, ok := remote[k]
		st, err := c.Stat(p.ID, k)
		switch {
		case !ok || e.Deleted:
			return errors.Is(err, remotefs.ErrNotFound)
		case err != nil:
			return false
		case e.Type == "dir":
			return st.Type == "dir"
		}
		return st.Type == "file" && st.Size == e.Size && st.MTime == e.MTime
	}

	// 1. Conflict copies: the losing version moves aside on its own side.
	moved := map[string]bool{}
	for _, d := range ds {
		if d.copy == "" || ctx.Err() != nil || broken != nil {
			continue
		}
		var err error
		if d.copyOn == fromLocal {
			if err = errOr(unchangedHere(d.path), errChanged); err == nil {
				err = dir.Rename(d.path, d.copy)
			}
		} else if err = errOr(unchangedThere(d.path), errChanged); err == nil {
			err = c.Rename(p.ID, d.path, d.copy)
		}
		note("conflict", d.path, err)
		if err == nil {
			moved[d.path] = true
		}
	}

	ok := map[string]bool{} // paths done, for the base
	// 2. Folders to create, parents first.
	slices.SortFunc(ds, func(a, b decision) int { return cmp.Compare(a.path, b.path) })
	for _, d := range ds {
		if d.final != "d" || d.from == "" || ctx.Err() != nil || broken != nil {
			ok[d.path] = d.from == "" && d.copy == ""
			continue
		}
		var err error
		if d.from == fromLocal {
			err = c.Mkdir(p.ID, d.path)
		} else {
			err = dir.Mkdir(d.path)
		}
		note("mkdir", d.path, err)
		ok[d.path] = err == nil
	}
	// 3. Files, then 4. deletions, deepest first.
	for _, d := range ds {
		if !strings.HasPrefix(d.final, "f:") || d.from == "" || ctx.Err() != nil || broken != nil {
			continue
		}
		if d.copy == "" && !moved[d.path] {
			// The side taking the change must still be as scanned.
			if d.from == fromLocal && remote[d.path].State() != "" && !unchangedThere(d.path) {
				note("push", d.path, errChanged)
				continue
			}
			if d.from == fromRemote && local[d.path].State() != "" && !unchangedHere(d.path) {
				note("pull", d.path, errChanged)
				continue
			}
		}
		if d.copy != "" && !moved[d.path] {
			continue // the loser couldn't move aside: nothing replaced
		}
		if d.from == fromLocal {
			f, e, err := dir.Open(d.path)
			if err == nil {
				le := local[d.path]
				if e.Size != le.Size || e.MTime != le.MTime {
					err = errChanged
				} else {
					_, err = c.PutFrom(p.ID, d.path, f, e, le.Chunks, true)
				}
				f.Close()
			}
			note("push", d.path, err)
			if err == nil {
				res.Pushed = append(res.Pushed, d.path)
				ok[d.path] = true
			}
		} else {
			e, cs, err := c.GetInto(p.ID, d.path, dir, d.path)
			note("pull", d.path, err)
			if err == nil {
				res.Pulled = append(res.Pulled, d.path)
				ok[d.path] = true
				st := "f:" + remotefs.ContentID(cs)
				d.final = st
				newBase[d.path] = st
				prev[d.path] = Entry{Path: d.path, Type: "file", Size: e.Size, Mode: e.Mode, MTime: e.MTime, ID: remotefs.ContentID(cs), Chunks: cs}
			}
		}
	}
	// Conflict copies travel to the side that doesn't have them.
	for _, d := range ds {
		if d.copy == "" || !moved[d.path] || ctx.Err() != nil || broken != nil {
			continue
		}
		var err error
		var st string
		if d.copyOn == fromLocal {
			f, e, err2 := dir.Open(d.copy)
			if err = err2; err == nil {
				le := local[d.path]
				_, err = c.PutFrom(p.ID, d.copy, f, e, le.Chunks, false)
				f.Close()
				st = le.State()
			}
		} else {
			var cs []manifest.Chunk
			_, cs, err = c.GetInto(p.ID, d.copy, dir, d.copy)
			st = "f:" + remotefs.ContentID(cs)
		}
		note("conflict", d.copy, err)
		if err == nil {
			newBase[d.copy] = st
		}
	}
	slices.SortFunc(ds, func(a, b decision) int { return cmp.Compare(b.path, a.path) })
	for _, d := range ds {
		if d.final != "" || d.from == "" || ctx.Err() != nil || broken != nil {
			continue
		}
		var err error
		if d.from == fromLocal { // deleted here: delete there
			if err = errOr(unchangedThere(d.path), errChanged); err == nil {
				if err = c.Remove(p.ID, d.path); errors.Is(err, remotefs.ErrNotFound) {
					err = nil
				} else if remote[d.path].Type == "dir" && remotefs.Coded(err) {
					continue // something left out is still inside: it stays
				}
			}
			if err == nil {
				res.Removed = append(res.Removed, d.path)
			}
		} else {
			if err = errOr(unchangedHere(d.path), errChanged); err == nil {
				if err = dir.Remove(d.path); errors.Is(err, remotefs.ErrNotFound) {
					err = nil
				} else if err != nil && local[d.path].Type == "dir" {
					continue // something left out is still inside: it stays
				}
			}
			if err == nil {
				res.Deleted = append(res.Deleted, d.path)
			}
		}
		note("delete", d.path, err)
		ok[d.path] = err == nil
	}
	for _, d := range ds {
		if ok[d.path] {
			if d.final == "" {
				delete(newBase, d.path)
			} else if strings.HasPrefix(d.final, "f:") && newBase[d.path] != "" && d.from == fromRemote {
				// set above from what actually arrived
			} else {
				newBase[d.path] = d.final
			}
		}
	}
	res.Bytes = c.Moved()
	sortResult(&res)
	if err := ctx.Err(); err != nil {
		return res, err // the base stays: the next run picks up from the files
	}
	if broken != nil {
		return res, broken
	}
	if err := c.Call("commit", commitMsg{Base: newBase}, nil); err != nil {
		return res, err
	}
	return res, s.settle(p.ID, newBase, prev)
}

func errOr(ok bool, err error) error {
	if ok {
		return nil
	}
	return err
}

func sortResult(r *Result) {
	for _, l := range []*[]string{&r.Pulled, &r.Pushed, &r.Deleted, &r.Removed, &r.Errors} {
		slices.Sort(*l)
	}
}
