package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/spf13/cobra"
)

// client returns a client for a running daemon, or nil if none runs.
func (a *app) client(ctx context.Context) (*daemon.Client, error) {
	c, err := daemon.Connect(ctx, a.state())
	if errors.Is(err, daemon.ErrNotRunning) {
		return nil, nil
	}
	return c, err
}

func newDaemon(a *app) *cobra.Command {
	var endpoint string
	var allowRemote, noReceive bool
	c := &cobra.Command{
		Use:   "daemon",
		Short: "Run the local API that the desktop app and other clients use",
		Long: `Run Halyard in the background and serve a local HTTP/JSON API for starting,
listing, pausing, and resuming sessions. While it runs, "halyard send",
"halyard status", "halyard pause", and "halyard resume" go through it, so
their sessions show in every client (the desktop app serves the same API).
Only one Halyard process uses a state directory at a time; others, such as
"halyard recv" or "send --code", stop with a message saying which holds it.

It also receives from paired devices (on the LAN and overlays, and through
the server when one is set) into Halyard in the Downloads folder, like the
desktop app. The API's /v1/receive changes the folder, makes it ask first,
or hides the device (/v1/visibility shows it for a while); --no-receive
turns receiving off.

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
				endpoint = daemon.DefaultEndpoint(a.state())
			}
			ln, info, err := daemon.Listen(endpoint, allowRemote)
			if err != nil {
				return err
			}
			a.progress("Halyard daemon listening on %s:%s (Ctrl-C to stop)\n", info.Network, info.Address)
			if !noReceive {
				a.progress("Receiving into %s\n", e.ReceiveSettings().Dest)
				go func() {
					if err := daemon.Receive(cmd.Context(), e); err != nil && cmd.Context().Err() == nil {
						a.progress("warning: not receiving: %v\n", err)
					}
				}()
			}
			return daemon.Serve(cmd.Context(), e, ln, info)
		},
	}
	c.Flags().StringVar(&endpoint, "listen", "", "unix:PATH or tcp:HOST:PORT (default: unix socket in the state directory; loopback TCP on Windows)")
	c.Flags().BoolVar(&allowRemote, "unsafe-allow-remote", false, "allow a non-loopback TCP address")
	c.Flags().BoolVar(&noReceive, "no-receive", false, "don't receive transfers (only serve the API)")
	c.Flags().BoolVar(&a.hidden, "hidden", false, "hide this device for this run, whatever the saved setting: no local-network announcement, identity probes answered only for paired devices")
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

func newCancel(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <session-id>",
		Short: "Cancel a session and delete what it saved",
		Long: `Stop a session and delete its saved state: for a send, the list of what
is left to send; for a receive, the partial data. It cannot be resumed
afterwards. Files already received in full stay where they are. Use
"halyard pause" instead to continue later.

With a daemon or the desktop app running, the session is cancelled there.`,
		Example: "  halyard cancel 3dielmmeykqis3srxpre56cy",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client(cmd.Context())
			if err != nil {
				return err
			}
			if c != nil {
				err = c.Cancel(cmd.Context(), args[0])
			} else {
				e, eerr := a.engine()
				if eerr != nil {
					return eerr
				}
				err = e.Cancel(args[0])
				e.Close()
			}
			if err != nil {
				return err
			}
			a.emit(map[string]string{"id": args[0], "state": "canceled"}, func(w io.Writer) {
				fmt.Fprintf(w, "Cancelled session %s\n", args[0])
			})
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

// sendViaDaemon starts the session in a running daemon or desktop app, so it
// shows there too (one session store). One-shot codes (--code, --join) need
// the engine here and are not routed.
func sendViaDaemon(a *app, cmd *cobra.Command, req engine.SendRequest) (handled bool, err error) {
	c, err := a.client(cmd.Context())
	if err != nil || c == nil {
		return err != nil, err
	}
	for i, p := range req.Paths { // the daemon has its own working directory
		if req.Paths[i], err = filepath.Abs(p); err != nil {
			return true, err
		}
	}
	info, err := c.Send(cmd.Context(), req)
	if err != nil {
		return true, err
	}
	a.progress("Sending session %s (%s) to %d recipient(s), %s, in the daemon\n",
		info.ID, info.Mode, len(info.Peers), units.Format(info.TotalBytes))
	final, err := c.Wait(cmd.Context(), info.ID)
	if err != nil { // interrupted: the daemon keeps the session
		return true, err
	}
	a.emit(final, func(w io.Writer) { printSession(w, final) })
	return true, sessionErr(final)
}
