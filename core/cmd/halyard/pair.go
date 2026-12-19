package main

import (
	"fmt"
	"io"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/spf13/cobra"
)

// DefaultPairAddr is where `halyard pair` listens for the other device.
const defaultPairAddr = "127.0.0.1:47475"

func newPair(a *app) *cobra.Command {
	var addr, name string
	var ttl time.Duration
	c := &cobra.Command{
		Use:   "pair [code]",
		Short: "Pair with another device using a short code",
		Long: `Pair two devices so they can send to each other. Run "halyard pair" on one
device: it shows a one-time code. Run "halyard pair <code>" on the other.
Both devices then record each other's verified identity.

A code works once: a wrong guess uses it up, and it expires after --ttl.`,
		Example: `  # Device 1
  halyard pair --name phone
  # Device 2
  halyard pair 1234-5678 --name laptop`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			var p peers.Peer
			if len(args) == 1 {
				p, err = e.PairJoin(cmd.Context(), addr, args[0], name)
			} else {
				ln, lerr := e.Transport().Listen(cmd.Context(), addr)
				if lerr != nil {
					return fmt.Errorf("cannot listen on %s: %w", addr, lerr)
				}
				o, oerr := e.PairOffer(ttl)
				if oerr != nil {
					return oerr
				}
				// The code is shown even with --json: the user must read it.
				fmt.Fprintf(a.stderr, "Pairing code: %s\nOn the other device run: halyard pair %s\n(this device: %s, listening on %s, code expires in %s)\n",
					o.Code, o.Code, identity.Display(e.Identity().ID()), ln.Addr(), ttl)
				p, err = e.PairAccept(cmd.Context(), ln, o, name)
			}
			if err != nil {
				return fmt.Errorf("pairing failed: %w", err)
			}
			a.emit(map[string]any{"paired": p.ID, "name": p.Name}, func(w io.Writer) {
				label := p.Name
				if label == "" {
					label = "(unnamed; use its ID with --peer)"
				}
				fmt.Fprintf(w, "Paired with %s %s\n", identity.Display(p.ID), label)
			})
			return nil
		},
	}
	c.Flags().StringVar(&addr, "addr", defaultPairAddr, "address to listen on (showing a code) or connect to (entering a code)")
	c.Flags().StringVar(&name, "name", "", "name to remember the other device by")
	c.Flags().DurationVar(&ttl, "ttl", 5*time.Minute, "how long the code stays valid")
	return c
}
