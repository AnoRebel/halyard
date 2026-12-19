package main

import (
	"errors"
	"fmt"
	"io"
	"runtime"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/spf13/cobra"
)

func newResume(a *app) *cobra.Command {
	var f recvFlags
	c := &cobra.Command{
		Use:   "resume <session-id>",
		Short: "Continue an interrupted session",
		Long: `Continue a paused or interrupted session. On the sending device this
reconnects to every recipient that has not finished and sends only the chunks
each one is missing. On the receiving device it waits for the sender to
reconnect for that session (the receive flags apply).`,
		Example: `  halyard status
  halyard resume 3dielmmeykqis3srxpre56cy`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if handled, err := resumeViaDaemon(a, cmd, args[0]); handled {
				return err
			}
			e, err := a.engine()
			if err != nil {
				return err
			}
			info, err := e.Resume(cmd.Context(), args[0])
			if errors.Is(err, engine.ErrReceiveSide) {
				e.Close()
				return receive(a, cmd, &f, args[0])
			}
			defer e.Close()
			if err != nil {
				return err
			}
			a.progress("Resuming session %s\n", info.ID)
			stop := watch(e, info.ID, info.TotalBytes, a.stderr, isTerminal(stderrFile(a)))
			final, err := e.Wait(cmd.Context(), info.ID)
			stop()
			if err != nil {
				final.State = engine.StatePaused
			}
			a.emit(final, func(w io.Writer) { printSession(w, final) })
			return sessionErr(final)
		},
	}
	f.register(c)
	return c
}

func newStatus(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "status [session-id]",
		Short: "List unfinished sessions",
		Long: `List sessions that can be resumed (and, with a running daemon, sessions in
progress), or show one session.`,
		Example: `  halyard status
  halyard status --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var list []engine.SessionInfo
			if c, err := a.client(cmd.Context()); err != nil {
				return err
			} else if c != nil {
				if list, err = c.Sessions(cmd.Context()); err != nil {
					return err
				}
			} else {
				e, err := a.engine()
				if err != nil {
					return err
				}
				list = e.Sessions()
				e.Close()
			}
			if len(args) == 1 {
				for _, s := range list {
					if s.ID == args[0] {
						a.emit(s, func(w io.Writer) { printSession(w, s) })
						return nil
					}
				}
				return fmt.Errorf("no session %s", args[0])
			}
			if list == nil {
				list = []engine.SessionInfo{}
			}
			a.emit(map[string]any{"sessions": list}, func(w io.Writer) {
				if len(list) == 0 {
					fmt.Fprintln(w, "No unfinished sessions.")
				}
				for _, s := range list {
					printSession(w, s)
				}
			})
			return nil
		},
	}
}

func newVersion(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Print the Halyard version",
		Long:    "Print the Halyard version, the Go version it was built with, and the platform.",
		Example: "  halyard version\n  halyard version --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			v := map[string]string{"version": version.Version, "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH}
			a.emit(v, func(w io.Writer) {
				fmt.Fprintf(w, "halyard %s (%s, %s/%s)\n", v["version"], v["go"], v["os"], v["arch"])
			})
			return nil
		},
	}
}
