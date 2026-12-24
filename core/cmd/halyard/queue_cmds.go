package main

import (
	"fmt"
	"io"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/spf13/cobra"
)

func newPriority(a *app) *cobra.Command {
	var top bool
	c := &cobra.Command{
		Use:   "priority <session-id> [high|normal|low]",
		Short: "Change which transfer goes first",
		Long: `Change a transfer's priority while it waits or runs. When as many run as
"halyard limits" allows, waiting ones start by priority, then in order of
arrival. A high one also interrupts a send of a lower priority, which goes on
by itself afterwards. --top makes a waiting transfer the next of its priority.

Transfers wait for each other in a daemon or the desktop app; "halyard send"
in a terminal without one starts at once.`,
		Example: `  halyard priority 3dielmmeykqis3srxpre56cy high
  halyard priority 3dielmmeykqis3srxpre56cy --top`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := ""
			if len(args) == 2 {
				p = args[1]
			} else if !top {
				return usagef("say high, normal or low, or use --top")
			}
			c, err := a.client(cmd.Context())
			if err != nil {
				return err
			}
			if c != nil {
				info, err := c.SetPriority(cmd.Context(), args[0], p, top)
				if err != nil {
					return err
				}
				a.emit(info, func(w io.Writer) { fmt.Fprintf(w, "Session %s: %s priority, %s\n", info.ID, info.Priority, info.State) })
				return nil
			}
			if top {
				return usagef("--top needs a running daemon or the desktop app: without one nothing waits")
			}
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if err := e.SetPriority(args[0], p); err != nil {
				return err
			}
			a.emit(map[string]string{"id": args[0], "priority": p}, func(w io.Writer) { fmt.Fprintf(w, "Session %s: %s priority\n", args[0], p) })
			return nil
		},
	}
	c.Flags().BoolVar(&top, "top", false, "make a waiting transfer the next of its priority")
	return c
}

func newLimits(a *app) *cobra.Command {
	var sends, receives int
	c := &cobra.Command{
		Use:   "limits",
		Short: "Show or set how many transfers run at once",
		Long: `Show, or with flags set, how many transfers run at once; the rest wait
their turn. Sending and receiving are counted apart, 3 each unless changed; 0
means no limit. Text, folder sync and shared folders don't count, nor does a
send whose device is away.`,
		Example: `  halyard limits
  halyard limits --sends 1 --receives 0`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			set := func(l *engine.TransferLimits) bool {
				if cmd.Flags().Changed("sends") {
					l.Sends = sends
				}
				if cmd.Flags().Changed("receives") {
					l.Receives = receives
				}
				return cmd.Flags().Changed("sends") || cmd.Flags().Changed("receives")
			}
			c, err := a.client(cmd.Context())
			if err != nil {
				return err
			}
			var l engine.TransferLimits
			if c != nil {
				if l, err = c.TransferLimits(cmd.Context()); err == nil && set(&l) {
					l, err = c.SetTransferLimits(cmd.Context(), l)
				}
			} else {
				e, eerr := a.engine()
				if eerr != nil {
					return eerr
				}
				defer e.Close()
				if l = e.TransferLimits(); set(&l) {
					err = e.SetTransferLimits(l)
				}
			}
			if err != nil {
				return err
			}
			a.emit(l, func(w io.Writer) {
				n := func(v int) string {
					if v == 0 {
						return "no limit"
					}
					return fmt.Sprint(v)
				}
				fmt.Fprintf(w, "Sending at once:   %s\nReceiving at once: %s\n", n(l.Sends), n(l.Receives))
			})
			return nil
		},
	}
	c.Flags().IntVar(&sends, "sends", 0, "how many sends run at once (0: no limit)")
	c.Flags().IntVar(&receives, "receives", 0, "how many receives run at once (0: no limit)")
	return c
}
