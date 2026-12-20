package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"golang.org/x/term"
)

// isCobraUsage matches cobra's flag/argument errors (cobra has no typed errors).
func isCobraUsage(err error) bool {
	s := err.Error()
	for _, p := range []string{"unknown flag", "unknown shorthand flag", "unknown command", "flag needs an argument", "invalid argument", "accepts ", "requires at least", "required flag"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func isTerminal(f *os.File) bool { return f != nil && term.IsTerminal(int(f.Fd())) }

// parseSize accepts plain bytes or a KB/MB/GB/TB (1000) or KiB/MiB/GiB/TiB
// (1024) suffix.
func parseSize(s string) (int64, error) {
	t := strings.TrimSpace(strings.ToUpper(s))
	mult := int64(1)
	for _, u := range []struct {
		suf string
		m   int64
	}{{"TIB", 1 << 40}, {"GIB", 1 << 30}, {"MIB", 1 << 20}, {"KIB", 1 << 10}, {"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"KB", 1e3}, {"B", 1}} {
		if strings.HasSuffix(t, u.suf) {
			t, mult = strings.TrimSpace(strings.TrimSuffix(t, u.suf)), u.m
			break
		}
	}
	n, err := strconv.ParseFloat(t, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid size %q (examples: 500MB, 2GiB)", s)
	}
	return int64(n * float64(mult)), nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func peerLabel(p engine.PeerState) string {
	if p.Name != "" {
		return p.Name
	}
	return identity.Display(p.ID)
}

// watch prints live progress for session sid to w until stop is called.
func watch(e *engine.Engine, sid string, total int64, w io.Writer, tty bool) (stop func()) {
	ch, unsub := e.Events(1024)
	done := make(chan struct{})
	go func() {
		defer close(done)
		last := time.Time{}
		for ev := range ch {
			if ev.Session != sid || ev.Kind != events.Progress {
				continue
			}
			if total == 0 {
				total = ev.TotalBytes
			}
			if !tty || time.Since(last) < 200*time.Millisecond {
				continue
			}
			last = time.Now()
			pct := 100.0
			if total > 0 {
				pct = float64(ev.Bytes) * 100 / float64(total)
			}
			fmt.Fprintf(w, "\r  %s  %5.1f%%  %s / %s   ", identity.Display(ev.Peer)[:9], pct, humanBytes(ev.Bytes), humanBytes(total))
		}
		if tty && !last.IsZero() {
			fmt.Fprint(w, "\r\033[K")
		}
	}()
	return func() { unsub(); <-done }
}

// printSession prints a final session summary.
func printSession(w io.Writer, i engine.SessionInfo) {
	fmt.Fprintf(w, "Session %s (%s, %s, %s): %s\n", i.ID, i.Direction, i.Mode, humanBytes(i.TotalBytes), i.State)
	for _, p := range i.Peers {
		line := fmt.Sprintf("  %-24s %-10s %s", peerLabel(p), p.State, humanBytes(p.Bytes))
		if p.Path != "" {
			line += "  via " + p.Path
		}
		if len(p.Fallback) > 0 {
			var failed []string
			for _, a := range p.Fallback {
				failed = append(failed, a.Endpoint.Transport+": "+a.Error)
			}
			line += " (after " + strings.Join(failed, "; ") + ")"
		}
		if p.Error != "" {
			line += "  " + p.Error
		}
		fmt.Fprintln(w, line)
	}
	for _, p := range i.Paths {
		if p != "" {
			fmt.Fprintln(w, "  saved", p)
		}
	}
	if i.Error != "" {
		fmt.Fprintln(w, "  "+i.Error)
	}
}

// sessionErr turns a non-completed final state into an error (exit 1).
func sessionErr(i engine.SessionInfo) error {
	switch i.State {
	case engine.StateCompleted:
		return nil
	case engine.StatePaused:
		return fmt.Errorf("session %s paused; continue with: halyard resume %s", i.ID, i.ID)
	case engine.StateDeclined:
		return fmt.Errorf("session %s was declined", i.ID)
	}
	if i.Error != "" {
		return fmt.Errorf("session %s failed: %s", i.ID, i.Error)
	}
	return fmt.Errorf("session %s failed", i.ID)
}

func stderrFile(a *app) *os.File {
	if f, ok := a.stderr.(*os.File); ok {
		return f
	}
	return nil
}
