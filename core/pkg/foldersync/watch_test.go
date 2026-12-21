package foldersync

import (
	"context"
	"testing"
	"time"
)

func TestWatch(t *testing.T) {
	for _, noEvents := range []bool{false, true} {
		st, root := Open(t.TempDir()), t.TempDir()
		p, _ := st.Add(Pair{Peer: "p", Root: root, Chunking: small, Exclude: []string{"*.tmp"}, Enabled: true})
		ix, _ := Scan(p, nil, time.Now())
		st.SaveIndex(p.ID, ix)
		ctx, cancel := context.WithCancel(context.Background())
		calls := make(chan time.Time, 16)
		o := WatchOptions{Debounce: 150 * time.Millisecond, Interval: time.Hour, NoEvents: noEvents}
		if noEvents { // nothing but the rescans: they catch changes too
			o.Interval = 200 * time.Millisecond
		}
		go st.Watch(ctx, p, o, func() { calls <- time.Now() })
		time.Sleep(100 * time.Millisecond) // watches set up
		wait := func(what string) {
			t.Helper()
			select {
			case <-calls:
			case <-time.After(3 * time.Second):
				t.Fatalf("noEvents=%v: no call after %s", noEvents, what)
			}
		}
		quiet := func(what string, d time.Duration) {
			t.Helper()
			select {
			case <-calls:
				t.Fatalf("noEvents=%v: called after %s", noEvents, what)
			case <-time.After(d):
			}
		}

		// A burst of writes is one call, after the debounce.
		start := time.Now()
		for i := range 5 {
			write(t, root, "a.txt", string(rune('a'+i)))
			time.Sleep(20 * time.Millisecond)
		}
		wait("a burst of writes")
		if !noEvents && time.Since(start) < 150*time.Millisecond {
			t.Fatal("called before the debounce")
		}
		if !noEvents {
			quiet("the burst was reported", 400*time.Millisecond)
			// A file in a new folder is seen too (the folder is watched).
			write(t, root, "new/deep/b.txt", "b")
			wait("a file in a new folder")
			time.Sleep(300 * time.Millisecond)
			for len(calls) > 0 {
				<-calls
			}
			// Excluded files don't count.
			write(t, root, "x.tmp", "ignored")
			quiet("an excluded file", 500*time.Millisecond)
		}
		cancel()
	}
}
