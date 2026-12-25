package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/spf13/cobra"
)

type recvFlags struct {
	listen, dest, conflict, join             string
	allowNone, keep, code, hidden, anonymous bool
	only, rename                             []string
}

func (f *recvFlags) register(c *cobra.Command) {
	c.Flags().StringVar(&f.listen, "listen", engine.DefaultAddr, "address to listen on: HOST:PORT (loopback TCP) or lan:HOST:PORT (QUIC on the network, e.g. lan:0.0.0.0:47474)")
	c.Flags().StringVarP(&f.dest, "dest", "d", ".", "directory to save received files in")
	c.Flags().StringVar(&f.conflict, "on-conflict", "rename", "when a file exists: rename, overwrite, or skip")
	c.Flags().BoolVar(&f.allowNone, "allow-unencrypted", false, "accept sessions sent with --encrypt=none")
	c.Flags().BoolVar(&f.hidden, "hidden", false, "don't announce this device on the local network, and answer identity probes only from paired devices")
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
	names, err := parseRenames(f.rename)
	if err != nil {
		return err
	}
	if len(f.only) == 0 && len(names) > 0 {
		f.only = []string{"*"}
	}
	if len(f.only) > 0 {
		if err := checkPatterns(f.only); err != nil {
			return err
		}
		o.Choose = chooseOnly(a, f.only, names)
	}
	a.hidden = f.hidden
	if f.anonymous && !f.code && f.join == "" {
		return usagef("--anonymous is for one-shot codes only (--code or --join): paired devices know this device by its key")
	}
	a.anonymous = f.anonymous
	a.hidden = a.hidden || f.anonymous // a throwaway identity has nothing to announce
	e, err := a.engine()
	if err != nil {
		return err
	}
	defer e.Close()
	if (f.code || f.join != "") && a.server == "" {
		return usageError{engine.ErrCodeNeedsServer}
	}
	ctx, cancel := context.WithCancelCause(cmd.Context())
	defer cancel(nil)
	// Server listeners first: once the main address accepts, all are ready.
	var lns []net.Listener
	if a.server != "" {
		if lns, err = e.ServerListeners(ctx); err != nil {
			return err
		}
	}
	ln, err := e.Listen(ctx, f.listen)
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
	switch {
	case f.code:
		c, err := e.NewCode(ctx)
		if err != nil {
			return err
		}
		o.Code = c
		showCode(a, c, "halyard send --join "+c.Code+" FILE", "send")
		go func() {
			if _, err := c.Wait(ctx); err != nil {
				cancel(err)
			}
		}()
	case f.join != "":
		p, err := e.JoinCode(ctx, f.join)
		if err != nil {
			return err
		}
		a.progress("Code accepted (device %s); waiting for it to send.\n", identity.Display(p.ID))
	}
	if f.keep {
		o.OnDone = func(i engine.SessionInfo) {
			a.emit(i, func(w io.Writer) { printSession(w, i) })
		}
		return e.ReceiveOn(ctx, lns, o)
	}
	o.Persist = !f.code && f.join == "" // a code's sender is trusted for one connection, and may be a browser tab that is gone
	o.OnDone = func(i engine.SessionInfo) {
		if o.Persist && i.State == engine.StatePaused {
			a.progress("Interrupted: the sender paused, or the connection was lost. What arrived is kept.\nWaiting for the sender to go on (halyard resume %s there). Ctrl-C to stop.\n", i.ID)
		}
	}
	info, err := e.ReceiveOnceOn(ctx, lns, o)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) && cmd.Context().Err() == nil {
			return cause
		}
		if errors.Is(err, ctx.Err()) {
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
Only paired devices can connect, or, with --code or --join, the one party that
uses the one-shot code (trusted for this run only, not paired). When a transfer is interrupted, recv goes on
waiting for the sender to resume it; partial data stays in --dest/.halyard-part
and finished files appear only after every byte is verified.

--only takes just the files that match a pattern: a name ('*.pdf'), a folder
('photos'), or a path ('photos/2026/*'). It also looks into ZIP files and
takes matching files out of them, unpacked into a folder named after the ZIP
file; only what that needs is transferred. A paired sender keeps the rest for
7 days (see "halyard files").`,
		Example: `  halyard recv
  halyard recv --dest ~/Downloads
  halyard recv --server wss://halyard.example.com/v1/ws --code       # show a one-shot code
  halyard recv --server wss://halyard.example.com/v1/ws --join 17-4821-7703
  halyard recv --keep --on-conflict skip
  halyard recv --only '*.pdf' --only 'photos.zip/2026/*'
  halyard recv --rename 'IMG_2041.jpg=beach.jpg' --rename 'trip=Holiday'
  halyard recv --listen lan:0.0.0.0:47474   # accept from other machines (QUIC)`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return receive(a, cmd, &f, "") },
	}
	f.register(c)
	c.Flags().BoolVar(&f.anonymous, "anonymous", false, anonymousHelp)
	c.Flags().BoolVar(&f.keep, "keep", false, "keep receiving after the first session")
	c.Flags().StringArrayVar(&f.only, "only", nil, "take only the files matching this pattern, ZIP contents included (repeatable)")
	c.Flags().StringArrayVar(&f.rename, "rename", nil, "save a file or folder under another name: OLD=NEW (repeatable)")
	c.Flags().BoolVar(&f.code, "code", false, "show a one-shot code for a sender that is not paired (needs --server)")
	c.Flags().StringVar(&f.join, "join", "", "receive from the sender that shows this one-shot code (needs --server)")
	c.MarkFlagsMutuallyExclusive("code", "join")
	return c
}

// showCode prints a one-shot code even with --json (as a JSON line on
// stderr then, so stdout stays one JSON document).
// showCode prints a one-time code, what the other side runs, and a QR code
// of the web app page (page: "send" or "receive"; "" for none) that uses it.
func showCode(a *app, c *engine.Code, other, page string) {
	if a.jsonOut {
		b, _ := json.Marshal(map[string]any{"code": c.Code, "expires": c.Expires})
		fmt.Fprintf(a.stderr, "%s\n", b)
		return
	}
	fmt.Fprintf(a.stderr, "Code: %s (valid until %s, one try)\nOn the other side: %s\n", c.Code, c.Expires.Local().Format("15:04"), other)
	if link := webCodeLink(a.server, page, c.Code); link != "" {
		fmt.Fprintf(a.stderr, "or in a browser: %s\n", link)
		showQR(a, a.stderr, link)
	}
}
