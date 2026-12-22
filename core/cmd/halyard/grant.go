package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/grants"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/spf13/cobra"
)

// Grant commands work on grants.json directly (a running daemon re-reads
// it on every request), so they don't need the daemon or the state lock.

func grantInfo(ps *peers.Store, g grants.Grant) daemon.GrantInfo {
	v := daemon.GrantInfo{Grant: g, Name: g.Name(), State: g.State(time.Now())}
	if g.Peer != "" {
		if p, err := ps.Find(g.Peer); err == nil {
			v.PeerName = p.Name
		}
	}
	return v
}

func expiry(d time.Duration) *time.Time {
	if d <= 0 {
		return nil
	}
	t := time.Now().Add(d).UTC().Truncate(time.Second)
	return &t
}

func newGrant(a *app) *cobra.Command {
	c := &cobra.Command{
		Use:   "grant",
		Short: "Let paired devices reach folders on this device",
		Long: `Grants let one paired device list, read and (if allowed) write files in one
folder on this device, and nothing outside it: no "..", no absolute paths,
no symlinks that lead out. Grants are read-only unless --write, can expire,
and can be revoked at any time; a revoke stops a connected device at its
next request. Every request a device makes is recorded on this device's
local event stream (op, folder, path, result) and sent nowhere.

The other device uses "halyard remote". For a device that isn't paired,
share a folder for one session with "halyard share".`,
		Example: `  halyard grant add --peer laptop ~/Shared
  halyard grant add --peer laptop ~/Inbox --write --expires 72h
  halyard grant list
  halyard grant revoke 3f2a9c01d4e5`,
	}
	var write bool
	var exp time.Duration
	add := &cobra.Command{
		Use:   "add --peer NAME FOLDER",
		Short: "Let a paired device reach a folder",
		Long: `Let a paired device list and read files in FOLDER (and below it), and with
--write also create, replace and delete them. Nothing outside FOLDER is
reachable. Prints the grant, whose ID the other commands take.`,
		Example: `  halyard grant add --peer laptop ~/Shared
  halyard grant add --peer phone ~/Inbox --write --expires 24h`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			peer, _ := cmd.Flags().GetString("peer")
			if peer == "" {
				return usagef("--peer is required")
			}
			root, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			ps := peers.Open(a.state())
			p, err := ps.Find(peer)
			if err != nil {
				return usageError{err}
			}
			g, err := grants.Open(a.state()).Add(grants.Grant{Peer: p.ID, Root: root, Write: write, Expires: expiry(exp)})
			if err != nil {
				return usageError{err}
			}
			v := grantInfo(ps, g)
			a.emit(v, func(w io.Writer) { printGrants(w, []daemon.GrantInfo{v}) })
			return nil
		},
	}
	add.Flags().String("peer", "", "the paired device (name or ID)")
	add.Flags().BoolVar(&write, "write", false, "also allow writing, creating and deleting files")
	add.Flags().DurationVar(&exp, "expires", 0, "end the grant after this long (e.g. 24h); default never")

	list := &cobra.Command{
		Use:   "list",
		Short: "List grants and their state (active, expired, revoked)",
		Long: `List every grant: its ID, device, folder, access, state and expiry. Expired
and revoked grants stay listed so you can see what happened.`,
		Example: `  halyard grant list
  halyard grant list --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ps := peers.Open(a.state())
			gs, err := grants.Open(a.state()).List()
			if err != nil {
				return err
			}
			out := make([]daemon.GrantInfo, 0, len(gs))
			for _, g := range gs {
				out = append(out, grantInfo(ps, g))
			}
			a.emit(map[string]any{"grants": out}, func(w io.Writer) { printGrants(w, out) })
			return nil
		},
	}

	revoke := &cobra.Command{
		Use:   "revoke ID",
		Short: "End a grant now",
		Long: `End a grant at once: a device connected through it is refused from its next
request on. The grant stays listed as revoked.`,
		Example: `  halyard grant revoke 3f2a9c01d4e5`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g, err := grants.Open(a.state()).Revoke(args[0])
			if err != nil {
				return usageError{err}
			}
			v := grantInfo(peers.Open(a.state()), g)
			a.emit(v, func(w io.Writer) { printGrants(w, []daemon.GrantInfo{v}) })
			return nil
		},
	}

	var readOnly, noExpiry bool
	edit := &cobra.Command{
		Use:   "edit ID [--write | --read-only] [--expires D | --no-expiry]",
		Short: "Change a grant's permission or expiry",
		Long: `Change what a grant allows, or when it ends. Flags not given keep their
current value. A revoked grant can't be changed; add a new one.`,
		Example: `  halyard grant edit 3f2a9c01d4e5 --write
  halyard grant edit 3f2a9c01d4e5 --read-only --expires 2h
  halyard grant edit 3f2a9c01d4e5 --no-expiry`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s := grants.Open(a.state())
			g, err := s.Get(args[0])
			if err != nil {
				return usageError{err}
			}
			w, e := g.Write, g.Expires
			switch {
			case write:
				w = true
			case readOnly:
				w = false
			}
			switch {
			case noExpiry:
				e = nil
			case exp > 0:
				e = expiry(exp)
			}
			if g, err = s.Edit(g.ID, w, e); err != nil {
				return usageError{err}
			}
			v := grantInfo(peers.Open(a.state()), g)
			a.emit(v, func(w io.Writer) { printGrants(w, []daemon.GrantInfo{v}) })
			return nil
		},
	}
	edit.Flags().BoolVar(&write, "write", false, "allow writing")
	edit.Flags().BoolVar(&readOnly, "read-only", false, "allow reading only")
	edit.Flags().DurationVar(&exp, "expires", 0, "end the grant this long from now")
	edit.Flags().BoolVar(&noExpiry, "no-expiry", false, "never expire")
	edit.MarkFlagsMutuallyExclusive("write", "read-only")
	edit.MarkFlagsMutuallyExclusive("expires", "no-expiry")

	c.AddCommand(add, list, edit, revoke)
	return c
}

func printGrants(w io.Writer, gs []daemon.GrantInfo) {
	if len(gs) == 0 {
		fmt.Fprintln(w, "No grants. Add one with: halyard grant add --peer NAME FOLDER")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tDEVICE\tFOLDER\tACCESS\tSTATE\tEXPIRES")
	for _, g := range gs {
		dev := g.PeerName
		if dev == "" && g.Peer != "" {
			dev = identity.Display(g.Peer)[:9]
		}
		if g.Code {
			dev = orDash(dev) + " (code)"
		}
		access := "read"
		if g.Write {
			access = "read-write"
		}
		exp := "never"
		if g.Expires != nil {
			exp = g.Expires.Local().Format(time.DateTime)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", g.ID, orDash(dev), g.Root, access, g.State, exp)
	}
	tw.Flush()
}

func newShare(a *app) *cobra.Command {
	var write bool
	var exp time.Duration
	c := &cobra.Command{
		Use:   "share FOLDER",
		Short: "Share a folder with a device that isn't paired, using a one-shot code",
		Long: `Show a one-shot code; the device that uses it (with "halyard remote --join
CODE ...") can list and read files in FOLDER, and write with --write, until
this command stops or --expires passes. The grant is removed when it stops.
Needs a rendezvous server (--server). For a paired device, use "halyard grant
add" instead: it needs nothing running.`,
		Example: `  halyard share --server wss://halyard.example.com/v1/ws ~/Shared
  halyard share --write --expires 1h ./drop-box`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			if _, err := grants.CanonicalRoot(root); err != nil {
				return usageError{err}
			}
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if a.server == "" {
				return usageError{fmt.Errorf("share needs a server: use --server (or HALYARD_SERVER)")}
			}
			ctx := cmd.Context()
			if exp > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, exp)
				defer cancel()
			}
			lns, err := e.ServerListeners(ctx)
			if err != nil {
				return err
			}
			ln, err := e.Listen(ctx, "")
			if err != nil {
				return err
			}
			lns = append(lns, ln)
			g, err := e.Grants().Add(grants.Grant{Code: true, Root: root, Write: write, Expires: expiry(exp)})
			if err != nil {
				return err
			}
			defer e.Grants().Remove(g.ID)
			code, err := e.NewCode(ctx)
			if err != nil {
				return err
			}
			showCode(a, code, "halyard remote --join "+code.Code+" ls", "")
			go func() {
				p, err := code.Wait(ctx)
				if err != nil {
					a.progress("Code not used: %v\n", err)
					return
				}
				if _, err := e.Grants().Bind(g.ID, p.ID); err == nil {
					a.progress("Device %s connected; sharing %s until you stop (Ctrl-C).\n", identity.Display(p.ID), root)
				}
			}()
			// Transfers are refused (no session matches "-"); fs connections
			// from the code's device are answered.
			e.ReceiveOn(ctx, lns, engine.ReceiveOptions{Dest: os.TempDir(), Only: "-", Code: code})
			a.progress("Stopped sharing %s.\n", root)
			return nil
		},
	}
	c.Flags().BoolVar(&write, "write", false, "also allow writing, creating and deleting files")
	c.Flags().DurationVar(&exp, "expires", 0, "stop sharing after this long")
	return c
}

// contactTTL is how long a device joined with a share code stays reachable
// by name (it can't send to this device or use its grants meanwhile).
const contactTTL = 24 * time.Hour

func newRemote(a *app) *cobra.Command {
	var peer, join, addr, mode, name string
	var overwrite bool
	run := func(cmd *cobra.Command, r remotefs.Request) error {
		if (peer == "") == (join == "") {
			return usagef("say which device: --peer NAME, or --join CODE")
		}
		m, err := secure.ParseMode(mode)
		if err != nil {
			return usageError{err}
		}
		var res remotefs.Result
		if c, err := a.client(cmd.Context()); err != nil {
			return err
		} else if c != nil && join == "" {
			res, err = c.Remote(cmd.Context(), daemon.RemoteRequest{Peer: peer, Addr: addr, Mode: mode, Request: r})
			if err != nil {
				return err
			}
		} else {
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if join != "" {
				if a.server == "" {
					return usagef("--join needs a server: use --server (or HALYARD_SERVER)")
				}
				p, err := e.JoinCode(cmd.Context(), join)
				if err != nil {
					return err
				}
				peer = p.ID
				if name == "" {
					name = "share-" + identity.Display(p.ID)[:4]
				}
				p.Name = name
				if err := e.Paired().Remember(p, time.Now().Add(contactTTL)); err != nil {
					return err
				}
				a.progress("Joined. For more commands, until %s: halyard remote --peer %s ...\n",
					time.Now().Add(contactTTL).Local().Format(time.DateTime), name)
			}
			rc, err := e.OpenRemote(cmd.Context(), peer, addr, m)
			if err != nil {
				return err
			}
			defer rc.Close()
			if res, err = remotefs.Do(rc, r); err != nil {
				return err
			}
		}
		a.emit(res, func(w io.Writer) { printRemote(w, r, res) })
		return nil
	}
	c := &cobra.Command{
		Use:   "remote",
		Short: "Browse, read and write folders another device shares with you",
		Long: `Use the folders another device granted you ("halyard grant add" there) or
shares with a one-shot code ("halyard share" there, then --join CODE here).
Paths start with the shared folder's name (or grant ID): Photos/2024/a.jpg.
After --join, the sharing device stays reachable by --peer NAME for 24 hours
(it is not paired: it can't send to you or use your folders).
Files move as verified, end-to-end encrypted chunks; an interrupted get or
put asks only for the chunks still missing when run again.`,
		Example: `  halyard remote roots --peer laptop
  halyard remote ls --peer laptop Photos/2024
  halyard remote get --peer laptop Photos/2024/a.jpg ./a.jpg
  halyard remote put --peer laptop ./report.pdf Inbox/report.pdf
  halyard remote --join 4821-1234-5678 ls --server wss://halyard.example.com/v1/ws`,
	}
	pf := c.PersistentFlags()
	pf.StringVar(&peer, "peer", "", "the paired device (name or ID)")
	pf.StringVar(&join, "join", "", "the device that shows this one-shot code (halyard share; needs --server)")
	pf.StringVar(&name, "name", "", "with --join: the name to reach that device by afterwards (default share-XXXX)")
	pf.StringVar(&addr, "addr", "", "connect to this address only")
	pf.StringVar(&mode, "mode", "e2e", "encryption: e2e or transport")
	cmdOf := func(use, short, long, example string, args cobra.PositionalArgs, req func([]string) remotefs.Request) *cobra.Command {
		return &cobra.Command{Use: use, Short: short, Long: long, Example: example, Args: args,
			RunE: func(cmd *cobra.Command, as []string) error { return run(cmd, req(as)) }}
	}
	put := cmdOf("put LOCAL FOLDER/PATH", "Write a local file to a shared folder (needs a read-write grant)",
		`Write LOCAL to FOLDER/PATH on the other device. Its folders are created as
needed. The file appears there only once every chunk has been verified. An
existing file is kept unless --overwrite.`,
		"  halyard remote put --peer laptop ./report.pdf Inbox/report.pdf\n  halyard remote put --peer laptop ./v2.pdf Inbox/report.pdf --overwrite",
		cobra.ExactArgs(2),
		func(as []string) remotefs.Request {
			return remotefs.Request{Op: "put", Local: as[0], Path: as[1], Overwrite: overwrite}
		})
	put.Flags().BoolVar(&overwrite, "overwrite", false, "replace a file that exists")
	c.AddCommand(
		cmdOf("roots", "List the folders the device shares with you",
			"List the folders the other device lets this one reach, with their grant IDs, access and expiry.",
			"  halyard remote roots --peer laptop", cobra.NoArgs,
			func([]string) remotefs.Request { return remotefs.Request{Op: "roots"} }),
		cmdOf("ls [FOLDER[/PATH]]", "List a shared folder (no argument: the shared folders)",
			"List the files and folders in FOLDER/PATH on the other device; without an argument, the shared folders (as roots).",
			"  halyard remote ls --peer laptop\n  halyard remote ls --peer laptop Photos/2024", cobra.MaximumNArgs(1),
			func(as []string) remotefs.Request {
				if len(as) == 0 {
					return remotefs.Request{Op: "roots"}
				}
				return remotefs.Request{Op: "list", Path: as[0]}
			}),
		cmdOf("stat FOLDER/PATH", "Describe a file or folder",
			"Show a file's or folder's type, size and modification time on the other device.",
			"  halyard remote stat --peer laptop Photos/2024/a.jpg", cobra.ExactArgs(1),
			func(as []string) remotefs.Request { return remotefs.Request{Op: "stat", Path: as[0]} }),
		cmdOf("get FOLDER/PATH [LOCAL]", "Read a file to this device (default: its name, here)",
			`Read FOLDER/PATH from the other device to LOCAL (default: its name in the
current folder). LOCAL appears only once every chunk has been verified; if
interrupted, running the same command again fetches only what's missing.`,
			"  halyard remote get --peer laptop Photos/2024/a.jpg\n  halyard remote get --peer laptop Photos/2024/a.jpg ~/Pictures/a.jpg", cobra.RangeArgs(1, 2),
			func(as []string) remotefs.Request {
				dst := filepath.Base(as[0])
				if len(as) == 2 {
					dst = as[1]
				}
				if abs, err := filepath.Abs(dst); err == nil {
					dst = abs // the daemon's working folder isn't ours
				}
				return remotefs.Request{Op: "get", Path: as[0], Local: dst}
			}),
		put,
		cmdOf("mkdir FOLDER/PATH", "Create a folder (needs a read-write grant)",
			"Create FOLDER/PATH, and any folders above it, on the other device.",
			"  halyard remote mkdir --peer laptop Inbox/2026", cobra.ExactArgs(1),
			func(as []string) remotefs.Request { return remotefs.Request{Op: "mkdir", Path: as[0]} }),
		cmdOf("rm FOLDER/PATH", "Delete a file or empty folder (needs a read-write grant)",
			"Delete a file, or an empty folder, on the other device.",
			"  halyard remote rm --peer laptop Inbox/old.txt", cobra.ExactArgs(1),
			func(as []string) remotefs.Request { return remotefs.Request{Op: "remove", Path: as[0]} }),
	)
	return c
}

func printRemote(w io.Writer, r remotefs.Request, res remotefs.Result) {
	switch {
	case r.Op == "roots":
		if len(res.Roots) == 0 {
			fmt.Fprintln(w, "That device shares no folders with you.")
			return
		}
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "FOLDER\tGRANT\tACCESS\tEXPIRES")
		for _, x := range res.Roots {
			access, exp := "read", "never"
			if x.Write {
				access = "read-write"
			}
			if x.Expires > 0 {
				exp = time.Unix(x.Expires, 0).Local().Format(time.DateTime)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", x.Name, x.Grant, access, exp)
		}
		tw.Flush()
	case r.Op == "list":
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		for _, e := range res.Entries {
			name, size := e.Name, units.Format(e.Size)
			if e.Type == "dir" {
				name, size = name+"/", "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", size, time.Unix(0, e.MTime).Local().Format(time.DateTime), name)
		}
		tw.Flush()
	case res.Entry != nil:
		e := res.Entry
		verb := map[string]string{"get": "Saved " + r.Local, "put": "Wrote " + r.Path}[r.Op]
		if verb == "" {
			verb = strings.TrimSuffix(e.Name, "/")
		}
		fmt.Fprintf(w, "%s (%s, %s, %s)\n", verb, e.Type, units.Format(e.Size), time.Unix(0, e.MTime).Local().Format(time.DateTime))
	default:
		fmt.Fprintln(w, "Done.")
	}
}
