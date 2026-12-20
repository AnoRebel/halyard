package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/spf13/cobra"
)

type recvFlags struct {
	listen, dest, conflict string
	allowNone, keep        bool
}

func (f *recvFlags) register(c *cobra.Command) {
	c.Flags().StringVar(&f.listen, "listen", engine.DefaultAddr, "address to listen on: HOST:PORT (loopback TCP) or lan:HOST:PORT (QUIC on the network, e.g. lan:0.0.0.0:47474)")
	c.Flags().StringVarP(&f.dest, "dest", "d", ".", "directory to save received files in")
	c.Flags().StringVar(&f.conflict, "on-conflict", "rename", "when a file exists: rename, overwrite, or skip")
	c.Flags().BoolVar(&f.allowNone, "allow-unencrypted", false, "accept sessions sent with --encrypt=none")
}

func (f *recvFlags) options() (engine.ReceiveOptions, error) {
	o := engine.ReceiveOptions{Dest: f.dest, AllowNone: f.allowNone, Collision: journal.Collision(f.conflict)}
	switch o.Collision {
	case journal.CollisionRename, journal.CollisionOverwrite, journal.CollisionSkip:
	default:
		return o, usagef("--on-conflict must be rename, overwrite, or skip")
	}
	if fi, err := os.Stat(f.dest); err != nil || !fi.IsDir() {
		return o, usagef("destination %q is not a directory", f.dest)
	}
	return o, nil
}

// receive listens and receives one session (or keeps going with keep).
func receive(a *app, cmd *cobra.Command, f *recvFlags, only string) error {
	o, err := f.options()
	if err != nil {
		return err
	}
	o.Only = only
	e, err := a.engine()
	if err != nil {
		return err
	}
	defer e.Close()
	// Server listeners first: once the main address accepts, all are ready.
	var lns []net.Listener
	if a.server != "" {
		for _, t := range []string{rendezvous.TransportPunch, rendezvous.TransportWebRTC, rendezvous.TransportRelay} {
			l, err := e.Listen(cmd.Context(), t+":")
			if err != nil {
				return fmt.Errorf("cannot listen through the rendezvous server (%s): %w", t, err)
			}
			lns = append(lns, l)
		}
	}
	ln, err := e.Listen(cmd.Context(), f.listen)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %w", f.listen, err)
	}
	lns = append([]net.Listener{ln}, lns...)
	if stop, err := e.Announce(ln); err != nil {
		a.progress("warning: not announced on the network (find this device by address instead): %v\n", err)
	} else {
		defer stop()
	}
	a.progress("Waiting for transfers on %s (this device: %s). Ctrl-C to stop.\n", ln.Addr(), identity.Display(e.Identity().ID()))
	if a.server != "" {
		a.progress("Also reachable through %s (hole punching, WebRTC, relay).\n", a.server)
	}
	if f.keep {
		o.OnDone = func(i engine.SessionInfo) {
			a.emit(i, func(w io.Writer) { printSession(w, i) })
		}
		return e.ReceiveOn(cmd.Context(), lns, o)
	}
	info, err := e.ReceiveOnceOn(cmd.Context(), lns, o)
	if err != nil {
		if errors.Is(err, cmd.Context().Err()) {
			return errors.New("stopped before any transfer arrived")
		}
		return err
	}
	a.emit(info, func(w io.Writer) {
		printSession(w, info)
		if info.Text != nil {
			fmt.Fprintf(w, "--- text (%s) ---\n%s\n", info.Text.ContentType, info.Text.Data)
		}
	})
	return sessionErr(info)
}

func newRecv(a *app) *cobra.Command {
	var f recvFlags
	c := &cobra.Command{
		Use:   "recv",
		Short: "Receive files or text from paired devices",
		Long: `Wait for a paired device to send something, save it to --dest, and exit.
Only paired devices can connect. Interrupted transfers resume automatically
the next time the sender connects; partial data stays in --dest/.halyard-part
and finished files appear only after every byte is verified.`,
		Example: `  halyard recv
  halyard recv --dest ~/Downloads
  halyard recv --keep --on-conflict skip
  halyard recv --listen lan:0.0.0.0:47474   # accept from other machines (QUIC)`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return receive(a, cmd, &f, "") },
	}
	f.register(c)
	c.Flags().BoolVar(&f.keep, "keep", false, "keep receiving after the first session")
	return c
}
