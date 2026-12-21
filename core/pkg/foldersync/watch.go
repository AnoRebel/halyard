package foldersync

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/fsnotify/fsnotify"
)

// WatchOptions for Watch.
type WatchOptions struct {
	// Debounce waits this long after the last change before calling
	// (default 2 s): a burst of writes becomes one sync.
	Debounce time.Duration
	// Interval rescans the folder this often (default 5 min) to catch what
	// notifications miss: dropped events, folders past the OS watch limit,
	// network drives.
	Interval time.Duration
	// NoEvents relies on the rescans alone (no OS notifications).
	NoEvents bool
}

// Watch calls changed when pair p's folder changes, until ctx ends. Changes
// come from OS notifications (debounced) and from periodic rescans that
// compare the folder with the saved index.
func (s *Store) Watch(ctx context.Context, p Pair, o WatchOptions, changed func()) error {
	if o.Debounce <= 0 {
		o.Debounce = 2 * time.Second
	}
	if o.Interval <= 0 {
		o.Interval = 5 * time.Minute
	}
	if o.NoEvents {
		return s.loop(ctx, p, o, changed, nil, nil, func(string) {})
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	addTree(w, p, p.Root)
	return s.loop(ctx, p, o, changed, w.Events, w.Errors, func(dir string) { addTree(w, p, dir) })
}

func (s *Store) loop(ctx context.Context, p Pair, o WatchOptions, changed func(), events <-chan fsnotify.Event, errs <-chan error, add func(string)) error {
	debounce := time.NewTimer(time.Hour)
	debounce.Stop()
	tick := time.NewTicker(o.Interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			rel, err := filepath.Rel(p.Root, ev.Name)
			if err != nil || strings.HasPrefix(filepath.Base(ev.Name), remotefs.TempPrefix) {
				continue
			}
			isDir := false
			if ev.Has(fsnotify.Create) {
				if fi, err := os.Lstat(ev.Name); err == nil && fi.IsDir() {
					isDir = true
					add(ev.Name)
				}
			}
			if !p.Wanted(filepath.ToSlash(rel), isDir) {
				continue
			}
			debounce.Reset(o.Debounce)
		case <-errs: // overflow and the like: the next rescan catches up
			tick.Reset(o.Debounce)
		case <-debounce.C:
			changed()
		case <-tick.C:
			tick.Reset(o.Interval)
			if s.differs(p) {
				changed()
			}
		}
	}
}

// differs rescans the folder and compares it with the saved index.
func (s *Store) differs(p Pair) bool {
	prev, err := s.LoadIndex(p.ID)
	if err != nil {
		return true
	}
	ix, err := Scan(p, prev, time.Now())
	if err != nil {
		return false
	}
	if len(ix) != len(prev) {
		return true
	}
	for k, e := range ix {
		o, ok := prev[k]
		if !ok || o.State() != e.State() || o.MTime != e.MTime || o.Size != e.Size {
			return true
		}
	}
	return false
}

// addTree watches dir and the wanted folders below it. A folder that can't
// be watched (OS limit) is left to the rescans.
func addTree(w *fsnotify.Watcher, p Pair, dir string) {
	filepath.WalkDir(dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if full != p.Root {
			rel, _ := filepath.Rel(p.Root, full)
			if !p.Wanted(filepath.ToSlash(rel), true) {
				return filepath.SkipDir
			}
		}
		w.Add(full)
		return nil
	})
}
