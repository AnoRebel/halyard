package main

import (
	"errors"
	"fmt"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"io"
	"os"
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
			fmt.Fprintf(w, "\r  %s  %5.1f%%  %s / %s%s   ", identity.Display(ev.Peer)[:9], pct, units.Format(ev.Bytes), units.Format(total),
				speedText(ev.BytesPerSecond, ev.ETASeconds, 0))
		}
		if tty && !last.IsZero() {
			fmt.Fprint(w, "\r\033[K")
		}
	}()
	return func() { unsub(); <-done }
}

// speedText is "  12.3 MiB/s, 0:42 left" while running, "  average
// 9.8 MiB/s" once done, or "" when unknown.
func speedText(speed float64, eta int64, average float64) string {
	switch {
	case speed > 0 && eta > 0:
		return fmt.Sprintf("  %s/s, %s left", units.Format(int64(speed)), clock(eta))
	case speed > 0:
		return fmt.Sprintf("  %s/s", units.Format(int64(speed)))
	case average > 0:
		return fmt.Sprintf("  average %s/s", units.Format(int64(average)))
	}
	return ""
}

// clock formats seconds as M:SS or H:MM:SS.
func clock(s int64) string {
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// printSession prints a final session summary.
func printSession(w io.Writer, i engine.SessionInfo) {
	took := ""
	if !i.StartedAt.IsZero() && !i.EndedAt.IsZero() {
		took = ", took " + clock(int64(i.EndedAt.Sub(i.StartedAt).Round(time.Second).Seconds()))
	}
	fmt.Fprintf(w, "Session %s (%s, %s, %s): %s%s\n", i.ID, i.Direction, i.Mode, units.Format(i.TotalBytes), i.State, took)
	for _, p := range i.Peers {
		line := fmt.Sprintf("  %-24s %-10s %s%s", peerLabel(p), p.State, units.Format(p.Bytes),
			speedText(p.BytesPerSecond, p.ETASeconds, p.AverageBytesPerSecond))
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
	if i.Left > 0 {
		more := ""
		if i.CanFetch {
			more = "; see them with: halyard files " + i.ID
		}
		fmt.Fprintf(w, "  %d left out%s\n", i.Left, more)
	}
	if i.Error != "" {
		fmt.Fprintln(w, "  "+i.Error)
	}
}

// reportedError is an error whose details were already printed (the final
// session, under --json): it sets the exit code without a second JSON object.
type reportedError struct{ error }

func (e reportedError) Unwrap() error { return e.error }

// sessionErr turns a non-completed final state into an error (exit 1). Call
// it after emitting the session: under --json the error is not printed again.
func sessionErr(i engine.SessionInfo) error {
	if err := sessionState(i); err != nil {
		return reportedError{err}
	}
	return nil
}

func sessionState(i engine.SessionInfo) error {
	switch i.State {
	case engine.StateCompleted, engine.StatePartial:
		return nil
	case engine.StatePaused:
		if i.Direction == "receive" {
			return fmt.Errorf("session %s was interrupted; what arrived is kept, and it goes on when the sender resumes it", i.ID)
		}
		return fmt.Errorf("session %s paused; continue with: halyard resume %s", i.ID, i.ID)
	case engine.StateDeclined:
		return fmt.Errorf("session %s was declined", i.ID)
	}
	msg := "session " + i.ID + " failed"
	if i.Error != "" {
		msg += ": " + i.Error
	}
	if i.Direction == "send" {
		msg += "; try again with: halyard resume " + i.ID
	}
	return errors.New(msg)
}

func stderrFile(a *app) *os.File {
	if f, ok := a.stderr.(*os.File); ok {
		return f
	}
	return nil
}
