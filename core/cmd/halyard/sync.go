package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/foldersync"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/spf13/cobra"
)

// Sync pairs live in sync.json; like grants, the commands that only change
// it work without the daemon (a running daemon picks changes up within 30 s).

func newSync(a *app) *cobra.Command {
	c := &cobra.Command{
		Use:   "sync",
		Short: "Keep a folder the same on two paired devices",
		Long: `A sync pair keeps a folder on this device and one on a paired device the same:
files added, changed, renamed or deleted on either side reach the other.
Only the changed parts of a file travel, and a moved file isn't sent again.

Add the pair on one device, then on the other with the ID it printed
(--id), each with its own folder. While "halyard daemon" (or the desktop
app) runs, pairs sync on their own: when files change, and again when the
other device can be reached after being away. "halyard sync run" syncs now.

When both devices changed the same file, the pair's policy decides:
  keep-both      the newer version keeps the name; the other is kept as
                 "name (conflict DATE TIME from DEVICE).ext" (the default)
  newest         the newer version wins; the other is replaced
  prefer-local   this device's version wins (the other device must use
                 prefer-remote)
  prefer-remote  the other device's version wins
A file deleted on one side and edited on the other comes back under
keep-both. Names starting with .halyard- are never synced.`,
		Example: `  halyard sync add --peer laptop ~/Notes
  halyard sync add --peer desktop --id 4c1d9e0a7b2f ~/Notes   # on the other device
  halyard sync list
  halyard sync run 4c1d9e0a7b2f --dry-run
  halyard sync off 4c1d9e0a7b2f`,
	}
	var id, policy string
	var include, exclude []string
	add := &cobra.Command{
		Use:   "add --peer NAME FOLDER",
		Short: "Sync a folder with a paired device",
		Long: `Sync FOLDER with a paired device. Prints the pair's ID: run the same command
on the other device with --id ID and its own folder. Folders may not
overlap another pair's. --include keeps only matching files (folders are
always walked); --exclude skips matching files and folders. Patterns
match a path's name or its whole path from FOLDER (e.g. "*.tmp",
"node_modules", "build/*").`,
		Example: `  halyard sync add --peer laptop ~/Notes
  halyard sync add --peer laptop --id 4c1d9e0a7b2f ~/Notes
  halyard sync add --peer nas ~/Photos --include '*.jpg' --include '*.heic' --policy newest`,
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
			p, err := daemon.AddSync(foldersync.Open(a.state()), ps,
				daemon.SyncRequest{ID: id, Peer: peer, Root: root, Policy: policy, Include: include, Exclude: exclude})
			if err != nil {
				return usageError{err}
			}
			v := daemon.SyncInfo{Pair: p}
			if d, err := ps.Find(p.Peer); err == nil {
				v.PeerName = d.Name
			}
			a.emit(v, func(w io.Writer) {
				printSyncs(w, []daemon.SyncInfo{v})
				if id == "" {
					fmt.Fprintf(w, "\nOn %s, run: halyard sync add --peer <this device> --id %s <folder>\n", orName(v), p.ID)
				}
			})
			return nil
		},
	}
	add.Flags().String("peer", "", "the paired device (name or ID)")
	add.Flags().StringVar(&id, "id", "", "join the pair the other device added (its ID)")
	add.Flags().StringVar(&policy, "policy", foldersync.KeepBoth, "conflict policy: "+strings.Join(foldersync.Policies, ", "))
	add.Flags().StringArrayVar(&include, "include", nil, "sync only files matching this pattern (repeatable)")
	add.Flags().StringArrayVar(&exclude, "exclude", nil, "skip files and folders matching this pattern (repeatable)")

	list := &cobra.Command{
		Use:     "list",
		Short:   "List sync pairs and how their last run went",
		Long:    `List every sync pair: ID, device, folder, policy, on or off, and the last run.`,
		Example: `  halyard sync list --json`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			l, err := daemon.Syncs(foldersync.Open(a.state()), peers.Open(a.state()))
			if err != nil {
				return err
			}
			a.emit(map[string]any{"pairs": l}, func(w io.Writer) { printSyncs(w, l) })
			return nil
		},
	}

	var dry bool
	var addr string
	run := &cobra.Command{
		Use:   "run ID",
		Short: "Sync a pair now",
		Long: `Sync a pair now and print what changed. The other device must be running
Halyard (daemon, desktop app, or "halyard recv"). With --dry-run nothing
changes on either device: it prints what a sync would do. Uses the daemon
when it runs.`,
		Example: `  halyard sync run 4c1d9e0a7b2f
  halyard sync run 4c1d9e0a7b2f --dry-run`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res foldersync.Result
			if c, err := a.client(cmd.Context()); err != nil {
				return err
			} else if c != nil {
				if res, err = c.RunSync(cmd.Context(), args[0], engine.SyncOptions{DryRun: dry, Addr: addr}); err != nil {
					return err
				}
			} else {
				e, err := a.engine()
				if err != nil {
					return err
				}
				defer e.Close()
				if res, err = e.SyncNow(cmd.Context(), args[0], engine.SyncOptions{DryRun: dry, Addr: addr}); err != nil {
					return err
				}
			}
			a.emit(res, func(w io.Writer) { printResult(w, res) })
			if len(res.Errors) > 0 {
				return fmt.Errorf("%d file(s) not synced; they're retried on the next run", len(res.Errors))
			}
			return nil
		},
	}
	run.Flags().BoolVar(&dry, "dry-run", false, "show what would change, change nothing")
	run.Flags().StringVar(&addr, "addr", "", "the other device's address, if it can't be found")

	toggle := func(use, short, long string, on bool) *cobra.Command {
		return &cobra.Command{
			Use:     use + " ID",
			Short:   short,
			Long:    long,
			Example: "  halyard sync " + use + " 4c1d9e0a7b2f",
			Args:    cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				p, err := daemon.EditSync(foldersync.Open(a.state()), args[0], daemon.SyncEdit{Enabled: &on})
				if err != nil {
					return usageError{err}
				}
				a.emit(p, func(w io.Writer) { fmt.Fprintf(w, "%s is %s\n", p.ID, onOff(p.Enabled)) })
				return nil
			},
		}
	}
	remove := &cobra.Command{
		Use:   "remove ID",
		Short: "Stop syncing a pair (its files stay)",
		Long: `Stop syncing a pair and forget its index on this device. The folder and its
files stay as they are on both devices.`,
		Example: `  halyard sync remove 4c1d9e0a7b2f`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := foldersync.Open(a.state()).Remove(args[0]); err != nil {
				return usageError{err}
			}
			a.progress("Removed %s; the files stay.\n", args[0])
			return nil
		},
	}
	c.AddCommand(add, list, run, toggle("on", "Turn a pair's syncing on",
		"Turn a pair on: while the daemon or desktop app runs, it syncs by itself again,\nstarting with whatever changed while it was off.", true),
		toggle("off", "Pause a pair (nothing syncs until on)",
			"Pause a pair: nothing syncs by itself until it's turned on again. Changes made\nmeanwhile sync then; \"halyard sync run\" still works.", false), remove)
	return c
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func orName(v daemon.SyncInfo) string {
	if v.PeerName != "" {
		return v.PeerName
	}
	return "the other device"
}

func printSyncs(w io.Writer, l []daemon.SyncInfo) {
	if len(l) == 0 {
		fmt.Fprintln(w, "No sync pairs. Add one: halyard sync add --peer NAME FOLDER")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tDEVICE\tFOLDER\tPOLICY\t\tLAST RUN")
	for _, p := range l {
		last := "never"
		if r := p.Last; r != nil {
			last = r.At.Local().Format(time.DateTime)
			switch {
			case r.Paused:
				last += ", waiting for the device"
			case r.Error != "":
				last += ", failed: " + r.Error
			case len(r.Errors) > 0:
				last += fmt.Sprintf(", %d file(s) left", len(r.Errors))
			default:
				last += ", ok"
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", p.ID, orName(p), p.Root, p.Policy, onOff(p.Enabled), last)
	}
	tw.Flush()
}

func printResult(w io.Writer, r foldersync.Result) {
	verb := map[bool]string{true: "would be ", false: ""}[r.DryRun]
	did := false
	for _, s := range []struct {
		what  string
		paths []string
	}{{"received", r.Pulled}, {"sent", r.Pushed}, {"deleted here", r.Deleted}, {"deleted there", r.Removed}, {"conflicts", r.Resolved}, {"not synced", r.Errors}} {
		if len(s.paths) == 0 {
			continue
		}
		did = true
		label := verb + s.what
		if s.what == "conflicts" || s.what == "not synced" {
			label = s.what
		}
		fmt.Fprintf(w, "%s (%d):\n", label, len(s.paths))
		for _, p := range s.paths {
			fmt.Fprintf(w, "  %s\n", p)
		}
	}
	if !did {
		fmt.Fprintln(w, "Already in sync.")
		return
	}
	if !r.DryRun {
		fmt.Fprintf(w, "%s moved\n", units.Format(r.Bytes))
	}
}
