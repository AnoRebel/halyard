package main

import (
	"bufio"
	"context"
	"fmt"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"io"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/spf13/cobra"
)

func newSend(a *app) *cobra.Command {
	var (
		to           []string
		text, ctype  string
		mode         string
		yesPlaintext bool
		parts        int
		partSize     string
		seeding      bool
		priority     string
		noCompress   bool
		source       string
		via          string
		code         bool
		join         []string
		rename       []string
	)
	c := &cobra.Command{
		Use:   "send [paths...]",
		Short: "Send files, folders, or text to paired devices",
		Long: `Send files and folders (recursively), or a text snippet with --text, to one
or more paired devices. A single session is created for all recipients; each
recipient progresses and can resume independently.

Peers are named with --peer as NAME, a device ID (or unique prefix), optionally
followed by @ADDRESS. With --source, the peer is looked up on that source
(lan, tailscale, netbird; see "halyard peers") and sent to over it. --peer
@SOURCE sends to every paired device found on that source. Otherwise the
peer's last known address is used. Without one, it is looked for on the local
network, Tailscale and NetBird, then at ` + engine.DefaultAddr + ` on this device.

A recipient that is not paired can use a one-shot code instead (needs
--server): --code shows a code for it to join with; --join uses the code it
shows; repeat --join, also alongside --peer, to send one session to several
recipients. A code works once and the trust lasts for this run only.

Use "-" as the only path to send standard input as text.`,
		Example: `  halyard send --peer laptop ./report.pdf
  halyard send --peer laptop --peer phone ./photos
  halyard send --peer laptop --text "meeting at 3"
  echo "secret" | halyard send --peer laptop -
  halyard send --peer laptop --parts 3 ./disk.img
  halyard send --peer laptop@127.0.0.1:47474 --encrypt=transport ./notes
  halyard send --peer laptop@lan:192.168.1.20:47474 ./report.pdf
  halyard send --peer laptop --source tailscale ./report.pdf
  halyard send --peer @netbird ./release.tar
  halyard send --server wss://halyard.example.com/v1/ws --code ./report.pdf   # show a one-shot code
  halyard send --server wss://halyard.example.com/v1/ws --join 17-4821-7703 ./report.pdf
  halyard send --server wss://halyard.example.com/v1/ws --peer laptop --join 17-4821-7703 --join 52-1290-3374 ./report.pdf`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && args[0] == "-" {
				b, err := io.ReadAll(io.LimitReader(a.stdin, 1<<20+1))
				if err != nil {
					return err
				}
				if len(b) > 1<<20 {
					return usagef("standard input is larger than 1 MiB; save it to a file and send the file")
				}
				text, args = string(b), nil
			}
			if (len(args) == 0) == (text == "") {
				return usagef("give files/folders to send, or --text")
			}
			if n := len(to); code && (n > 0 || len(join) > 0) {
				return usagef("--code is for one recipient: use --peer and --join together instead")
			} else if n == 0 && !code && len(join) == 0 {
				return usagef("name at least one recipient with --peer (or use a one-shot --code)")
			}
			if a.anonymous && (len(to) > 0 || (!code && len(join) == 0)) {
				return usagef("--anonymous is for one-shot codes only (--code or --join, without --peer): paired devices know this device by its key")
			}
			m, err := secure.ParseMode(mode)
			if err != nil {
				return usageError{err}
			}
			if m == secure.ModeNone && !yesPlaintext {
				if !isTerminal(a.stdin) || a.jsonOut {
					return usagef("unencrypted sending (--encrypt=none) needs confirmation: add --yes-unencrypted")
				}
				fmt.Fprint(a.stderr, "Send WITHOUT encryption? Anyone on the path can read it. [y/N] ")
				ans, _ := bufio.NewReader(a.stdin).ReadString('\n')
				if s := strings.ToLower(strings.TrimSpace(ans)); s != "y" && s != "yes" {
					return usagef("cancelled")
				}
			}
			req := engine.SendRequest{Paths: args, Text: text, ContentType: ctype, Mode: string(m),
				Parts: parts, Seeding: seeding, NoCompression: noCompress, Priority: priority}
			names, err := parseRenames(rename)
			if err != nil {
				return err
			}
			if len(names) > 0 {
				if req.Names, err = sendNames(req.Paths, names); err != nil {
					return err
				}
			}
			if partSize != "" {
				if req.PartSize, err = units.ParseSize(partSize); err != nil {
					return usageError{err}
				}
			}
			for _, t := range to {
				name, addr, _ := strings.Cut(t, "@")
				if via != "" && (addr != "" || source != "" || strings.HasPrefix(name, "@")) {
					return usagef("--via is for a named peer without @ADDRESS, --source or a group")
				}
				req.To = append(req.To, engine.Target{Peer: name, Addr: addr, Source: source, Via: via})
			}
			if !code && len(join) == 0 {
				if handled, err := sendViaDaemon(a, cmd, req); handled {
					return err
				}
			}
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if code {
				p, err := codePeer(cmd.Context(), a, e, true, "")
				if err != nil {
					return err
				}
				req.To = []engine.Target{{Peer: p.ID}}
			}
			for _, j := range join { // each code adds one recipient to the same session
				p, err := codePeer(cmd.Context(), a, e, false, j)
				if err != nil {
					return err
				}
				req.To = append(req.To, engine.Target{Peer: p.ID})
			}
			info, err := e.Send(cmd.Context(), req)
			if err != nil {
				return err
			}
			a.progress("Sending session %s (%s) to %d recipient(s), %s\n",
				info.ID, info.Mode, len(info.Peers), units.Format(info.TotalBytes))
			stop := watch(e, info.ID, info.TotalBytes, a.stderr, !a.jsonOut && isTerminal(stderrFile(a)))
			final, err := e.Wait(cmd.Context(), info.ID)
			stop()
			if err != nil { // interrupted (Ctrl-C): state is kept
				final.State = engine.StatePaused
			}
			a.emit(final, func(w io.Writer) { printSession(w, final) })
			return sessionErr(final)
		},
	}
	f := c.Flags()
	f.StringArrayVar(&to, "peer", nil, "recipient: NAME or device ID, optionally NAME@ADDRESS where ADDRESS is HOST:PORT (loopback) or lan:HOST:PORT (repeatable)")
	f.StringVar(&text, "text", "", "send this text instead of files")
	f.StringVar(&ctype, "content-type", "", "content type of --text (default text/plain; charset=utf-8)")
	f.StringVar(&mode, "encrypt", "e2e", "encryption: e2e (end-to-end), transport (TLS/QUIC only), or none")
	f.BoolVar(&yesPlaintext, "yes-unencrypted", false, "confirm --encrypt=none without a prompt")
	f.StringArrayVar(&rename, "rename", nil, "send a file or folder under another name: OLD=NEW (repeatable)")
	f.IntVar(&parts, "parts", 0, "split into N parts that can be received separately")
	f.StringVar(&partSize, "part-size", "", "split into parts of about this size (e.g. 500MB, 2GiB)")
	f.StringVar(&priority, "priority", "normal", "high, normal or low: which transfer goes first when a daemon or the desktop app runs as many as it may (see \"halyard limits\")")
	f.BoolVar(&seeding, "seeding", false, "let recipients serve verified chunks to each other")
	f.BoolVar(&noCompress, "no-compress", false, "never compress chunks")
	f.StringVar(&source, "source", "", "find recipients without an @ADDRESS on this source: lan, tailscale, or netbird")
	f.StringVar(&via, "via", "", "send over this one of the recipients' connections only, no fallback: lan, tailscale, netbird, manual, punched or relay (see halyard peers)")
	f.BoolVar(&code, "code", false, "show a one-shot code for a recipient that is not paired (needs --server)")
	f.StringArrayVar(&join, "join", nil, "send to the recipient that shows this one-shot code (needs --server; repeatable, and combines with --peer)")
	f.BoolVar(&a.anonymous, "anonymous", false, anonymousHelp)
	c.MarkFlagsMutuallyExclusive("parts", "part-size")
	return c
}

const anonymousHelp = "use a throwaway identity for this transfer (codes and drop links only): it is not this device's, and nothing about the transfer is kept once it ends, so it can't be resumed after this command exits"

// codePeer runs a one-shot code exchange (showing a code, or using the
// other side's) and returns the peer it trusts for this run.
func codePeer(ctx context.Context, a *app, e *engine.Engine, code bool, join string) (peers.Peer, error) {
	if a.server == "" {
		return peers.Peer{}, usageError{engine.ErrCodeNeedsServer}
	}
	if join != "" {
		return e.JoinCode(ctx, join)
	}
	lns, err := e.ServerListeners(ctx)
	if err != nil {
		return peers.Peer{}, err
	}
	c, err := e.NewCode(ctx)
	if err != nil {
		for _, l := range lns {
			l.Close()
		}
		return peers.Peer{}, err
	}
	showCode(a, c, "halyard recv --join "+c.Code, "receive")
	return e.AwaitCode(ctx, lns, c)
}
