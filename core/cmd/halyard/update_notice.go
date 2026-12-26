package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/AnoRebel/halyard/core/pkg/changelog"
	"github.com/AnoRebel/halyard/core/pkg/update"
)

const (
	noticeEvery   = 24 * time.Hour
	noticeWait    = 2 * time.Second // the longest a finished command waits for the answer
	noticeChanges = 5
	noticeStamp   = "update-notice" // in the state folder; its time is the last look
)

// quietCommands never look for updates: they do it themselves, run as a
// service, or print something other programs read.
var quietCommands = []string{"update", "daemon", "changelog", "help", "completion", "man", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd}

// noticeUpdate looks for a newer release beside cmd, at most once a day and
// only for a person at a terminal. The returned function, called when the
// command is done, tells them. Problems are silent: nobody asked.
func (a *app) noticeUpdate(cmd *cobra.Command) func() {
	none := func() {}
	top := cmd
	for top.HasParent() && top.Parent().HasParent() {
		top = top.Parent()
	}
	if a.jsonOut || a.anonymous || !isTerminal(stderrFile(a)) || !isTerminal(a.stdin) || slices.Contains(quietCommands, top.Name()) ||
		os.Getenv("HALYARD_NO_UPDATE_CHECK") != "" || os.Getenv("CI") != "" {
		return none
	}
	src, err := updateFrom("stable")
	if err != nil {
		return none
	}
	stamp := filepath.Join(a.state(), noticeStamp)
	if fi, err := os.Stat(stamp); err == nil && time.Since(fi.ModTime()).Abs() < noticeEvery {
		return none
	}
	// Without a state folder this is a first run: nothing to say yet. The
	// stamp comes first, so an unreachable server isn't asked every time.
	if os.WriteFile(stamp, nil, 0o600) != nil || os.Chtimes(stamp, time.Time{}, time.Now()) != nil {
		return none
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	got := make(chan updateResult, 1)
	go func() {
		r, _, err := src.look(ctx)
		if err != nil {
			r.Available = ""
		}
		if exe, err := os.Executable(); err == nil {
			if exe, err = filepath.EvalSymlinks(exe); err == nil {
				r.SelfUpdate, r.Reason = update.SelfUpdatable(exe)
			}
		}
		got <- r
	}()
	return func() {
		defer cancel()
		select {
		case r := <-got:
			printNotice(a.stderr, r)
		case <-time.After(noticeWait):
		}
	}
}

// printNotice is a quick look at an update: required steps, then the first
// changes to the command line.
func printNotice(w io.Writer, r updateResult) {
	if r.Available == "" {
		return
	}
	fmt.Fprintf(w, "\nhalyard %s is available (you have %s).\n", r.Available, r.Current)
	if r.Changes != nil {
		var steps, changes []changelog.Entry
		for _, v := range r.Changes.Versions {
			steps = append(steps, v.Actions...)
			for _, e := range v.Entries {
				if e.Component == "" || e.Component == "cli" || e.Component == "core" {
					changes = append(changes, e)
				}
			}
		}
		if len(steps) > 0 {
			fmt.Fprintln(w, "Action required:")
			for _, e := range steps {
				fmt.Fprintf(w, "  - %s\n", e.Text)
			}
		}
		if len(changes) > 0 {
			fmt.Fprintln(w, "What's new:")
			for _, e := range changes[:min(len(changes), noticeChanges)] {
				fmt.Fprintf(w, "  - %s\n", e.Text)
			}
			if n := len(changes) - noticeChanges; n > 0 {
				fmt.Fprintf(w, "  and %d more\n", n)
			}
		}
	}
	if r.SelfUpdate {
		fmt.Fprintln(w, "`halyard update --check` lists every change, `halyard update` installs it.")
	} else {
		fmt.Fprintln(w, "`halyard update --check` lists every change and says how to get it.")
	}
}
