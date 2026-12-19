package main

import (
	"context"
	"errors"
	"io"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/spf13/cobra"
)

// client returns a client for a running daemon, or nil if none runs.
func (a *app) client(ctx context.Context) (*daemon.Client, error) {
	c, err := daemon.Connect(ctx, a.stateDir)
	if errors.Is(err, daemon.ErrNotRunning) {
		return nil, nil
	}
	return c, err
}

func newDaemon(a *app) *cobra.Command {
	var endpoint string
	var allowRemote bool
	c := &cobra.Command{
		Use:   "daemon",
		Short: "Run the local API that the desktop app and other clients use",
		Long: `Run Halyard in the background and serve a local HTTP/JSON API for starting,
listing, pausing, and resuming sessions. While it runs, "halyard status",
"halyard pause", and "halyard resume" go through it.

The API listens on an owner-only unix socket (Unix) or loopback TCP
(Windows). Every request needs the token in <state>/daemon.token as an
"Authorization: Bearer <token>" header. Non-loopback addresses are refused
unless --unsafe-allow-remote is given.`,
		Example: `  halyard daemon
  halyard daemon --listen tcp:127.0.0.1:47476
  curl --unix-socket ~/.config/halyard/daemon.sock \
    -H "Authorization: Bearer $(cat ~/.config/halyard/daemon.token)" http://halyard/v1/sessions`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if c, _ := a.client(cmd.Context()); c != nil {
				return errors.New("a daemon is already running for this state directory")
			}
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if endpoint == "" {
				endpoint = daemon.DefaultEndpoint(a.stateDir)
			}
			ln, info, err := daemon.Listen(endpoint, allowRemote)
			if err != nil {
				return err
			}
			a.progress("Halyard daemon listening on %s:%s (Ctrl-C to stop)\n", info.Network, info.Address)
			return daemon.Serve(cmd.Context(), e, ln, info)
		},
	}
	c.Flags().StringVar(&endpoint, "listen", "", "unix:PATH or tcp:HOST:PORT (default: unix socket in the state directory; loopback TCP on Windows)")
	c.Flags().BoolVar(&allowRemote, "unsafe-allow-remote", false, "allow a non-loopback TCP address")
	return c
}

func newPause(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "pause <session-id>",
		Short: "Pause a session running in the daemon",
		Long: `Pause a session that the daemon is running; continue it later with
"halyard resume". A transfer started by "halyard send" in a terminal is
paused with Ctrl-C instead.`,
		Example: "  halyard pause 3dielmmeykqis3srxpre56cy",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client(cmd.Context())
			if err != nil {
				return err
			}
			if c == nil {
				return errors.New("no daemon is running; stop a terminal transfer with Ctrl-C")
			}
			info, err := c.Pause(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			a.emit(info, func(w io.Writer) { printSession(w, info) })
			return nil
		},
	}
}

// resumeViaDaemon resumes in the daemon and waits; handled=false means the
// caller should resume in-process.
func resumeViaDaemon(a *app, cmd *cobra.Command, id string) (handled bool, err error) {
	c, err := a.client(cmd.Context())
	if err != nil || c == nil {
		return err != nil, err
	}
	if _, err := c.Resume(cmd.Context(), id); err != nil {
		if err.Error() == engine.ErrReceiveSide.Error() {
			return false, nil
		}
		return true, err
	}
	a.progress("Resuming session %s in the daemon\n", id)
	final, err := c.Wait(cmd.Context(), id)
	if err != nil {
		return true, err
	}
	a.emit(final, func(w io.Writer) { printSession(w, final) })
	return true, sessionErr(final)
}
