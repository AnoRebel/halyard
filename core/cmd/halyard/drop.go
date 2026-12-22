package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/units"
)

func newDrop(a *app) *cobra.Command {
	c := &cobra.Command{
		Use:   "drop",
		Short: "Leave files on a server for someone who is offline",
		Long: `Store-and-forward: "drop send" packs files or text into one end-to-end
encrypted drop and uploads it to the server (--server); the recipient fetches it
later with "drop get", even after you have gone offline.

A drop sealed to a paired device (--to) can only be opened by that device, and
is deleted from the server once it has fetched it. A link drop (no --to) prints
a link that holds the key after "#": anyone with the link can open it until it
expires, so share it like a password. The server only ever stores ciphertext.
Unlike live transfers, drops are not forward-secret: whoever later steals the
recipient's device key can open drops it has not fetched yet.`,
		Example: `  halyard drop send --to laptop ./report.pdf
  halyard drop send --ttl 2h ./photos
  halyard drop list
  halyard drop get 'https://halyard.example.com/d/ID#KEY'
  halyard drop get ID --dest ~/Downloads`,
	}
	c.AddCommand(newDropSend(a), newDropList(a), newDropGet(a), newDropDelete(a))
	return c
}

func newDropSend(a *app) *cobra.Command {
	var req engine.DropRequest
	var ttl time.Duration
	c := &cobra.Command{
		Use:   "send [paths...]",
		Short: "Upload files or text as an encrypted drop",
		Long: `Upload files and folders, or --text, as one encrypted drop. With --to the drop is
sealed to that paired device; without it, the command prints a link to share.`,
		Example: `  halyard drop send --to laptop ./report.pdf
  halyard drop send --text "door code 4711" --ttl 1h
  halyard drop send ./photos`,
		RunE: func(cmd *cobra.Command, args []string) error {
			req.Paths, req.TTL = args, ttl
			if (len(args) == 0) == (req.Text == "") {
				return usagef("give files/folders to drop, or --text")
			}
			if a.anonymous && req.To != "" {
				return usagef("--anonymous is for link drops only: a sealed drop tells the paired device who sent it")
			}
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if !a.jsonOut && isTerminal(stderrFile(a)) {
				req.Progress = func(sent, total int64) {
					fmt.Fprintf(a.stderr, "\rUploading %s / %s", units.Format(sent), units.Format(total))
				}
			}
			res, err := e.SendDrop(cmd.Context(), req)
			if req.Progress != nil {
				fmt.Fprintln(a.stderr)
			}
			if err != nil {
				return err
			}
			a.emit(res, func(w io.Writer) {
				if res.Link != "" {
					fmt.Fprintf(w, "Link (anyone with it can open the drop until %s):\n%s\n", res.Expires.Local().Format(time.DateTime), res.Link)
					showQR(a, w, res.Link)
				} else {
					fmt.Fprintf(w, "Sealed for %s: it waits on the server until %s (drop %s, %s)\n",
						nameOf(e, res.To), res.Expires.Local().Format(time.DateTime), res.ID, units.Format(res.Size))
				}
			})
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&req.To, "to", "", "paired device to seal the drop to; without it you get a link")
	f.StringVar(&req.Text, "text", "", "drop this text instead of files")
	f.StringVar(&req.ContentType, "content-type", "", "content type of --text (default text/plain; charset=utf-8)")
	f.DurationVar(&ttl, "ttl", 0, "keep the drop this long (the server's default and maximum apply)")
	f.BoolVar(&req.NoCompression, "no-compress", false, "never compress chunks")
	f.BoolVar(&a.anonymous, "anonymous", false, anonymousHelp)
	return c
}

func newDropList(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Short:   "List drops waiting for this device",
		Long:    "List the drops sealed to this device that wait on the server (--server), with\ntheir sender, size, and when they expire. Fetch one with \"drop get ID\".",
		Example: "  halyard drop list\n  halyard drop list --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			ds, err := e.ListDrops(cmd.Context())
			if err != nil {
				return err
			}
			a.emit(ds, func(w io.Writer) {
				if len(ds) == 0 {
					fmt.Fprintln(w, "No drops wait for this device.")
				}
				for _, d := range ds {
					fmt.Fprintf(w, "%s  from %s  %s  until %s\n", d.ID, nameOf(e, d.From), units.Format(d.Size), d.Expires.Local().Format(time.DateTime))
				}
			})
			return nil
		},
	}
}

func newDropGet(a *app) *cobra.Command {
	var dest, conflict string
	c := &cobra.Command{
		Use:   "get LINK|ID",
		Short: "Download and decrypt a drop",
		Long: `Fetch a drop by its link, or by the ID (or a unique prefix) of a drop sealed to
this device (see "drop list"), decrypt it, and save it to --dest. A sealed drop
is deleted from the server once it is saved. An interrupted download resumes
the next time.`,
		Example: `  halyard drop get 'https://halyard.example.com/d/ID#KEY'
  halyard drop get 3fa9 --dest ~/Downloads`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f := engine.DropFetch{Ref: args[0], Dest: dest, Collision: journal.Collision(conflict)}
			if a.anonymous && !strings.Contains(f.Ref, "#") {
				return usagef("--anonymous is for drop links only: a drop sealed to this device needs this device's key")
			}
			switch f.Collision {
			case journal.CollisionRename, journal.CollisionOverwrite, journal.CollisionSkip:
			default:
				return usagef("--on-conflict must be rename, overwrite, or skip")
			}
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if !a.jsonOut && isTerminal(stderrFile(a)) {
				f.Progress = func(got, _ int64) { fmt.Fprintf(a.stderr, "\rDownloading %s", units.Format(got)) }
			}
			res, err := e.ReceiveDrop(cmd.Context(), f)
			if f.Progress != nil {
				fmt.Fprintln(a.stderr)
			}
			if res == nil {
				return err
			}
			out := struct {
				Session string   `json:"session"`
				From    string   `json:"from"`
				Paths   []string `json:"paths,omitempty"`
				Text    any      `json:"text,omitempty"`
			}{res.SessionID, res.Manifest.Sender.ID, res.Paths, res.Text}
			a.emit(out, func(w io.Writer) {
				fmt.Fprintf(w, "Drop from %s\n", nameOf(e, out.From))
				for _, p := range res.Paths {
					fmt.Fprintf(w, "  %s\n", p)
				}
				if res.Text != nil {
					fmt.Fprintf(w, "--- text (%s) ---\n%s\n", res.Text.ContentType, res.Text.Data)
				}
			})
			return err // set when the drop could not be deleted from the server
		},
	}
	c.Flags().StringVarP(&dest, "dest", "d", ".", "directory to save the drop's files in")
	c.Flags().BoolVar(&a.anonymous, "anonymous", false, anonymousHelp)
	c.Flags().StringVar(&conflict, "on-conflict", "rename", "when a file exists: rename, overwrite, or skip")
	return c
}

func newDropDelete(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "delete ID",
		Short:   "Delete a drop you uploaded or that waits for this device",
		Long:    "Delete a drop from the server before it expires. Its uploader and, for a sealed\ndrop, its recipient may delete it.",
		Example: "  halyard drop delete 3fa9c1…",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if err := e.DeleteDrop(cmd.Context(), args[0]); err != nil {
				return err
			}
			a.emit(map[string]string{"deleted": args[0]}, func(w io.Writer) { fmt.Fprintf(w, "Deleted drop %s\n", args[0]) })
			return nil
		},
	}
}

// nameOf is a paired device's name, or its short ID for others.
func nameOf(e *engine.Engine, id string) string {
	if p, err := e.Paired().Find(id); err == nil && p.Name != "" {
		return p.Name
	}
	return identity.Display(id)
}
