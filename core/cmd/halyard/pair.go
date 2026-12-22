package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/spf13/cobra"
)

// DefaultPairAddr is where `halyard pair` listens for the other device.
const defaultPairAddr = "127.0.0.1:47475"

func newPair(a *app) *cobra.Command {
	var addr, name string
	var ttl time.Duration
	var ticket bool
	c := &cobra.Command{
		Use:   "pair [code | ticket]",
		Short: "Pair with another device using a short code or a ticket",
		Long: `Pair two devices so they can send to each other. Run "halyard pair" on one
device: it shows a one-time code. Run "halyard pair <code>" on the other.
Both devices then record each other's verified identity.

With --ticket, the first device shows a ticket instead: a line (and a
halyard:// link) naming its network addresses and identity key, to copy to
the other device, over a chat or a note, for example. Run
"halyard pair <ticket>" there (the link works too, as does opening it in the
desktop app). A ticket reaches the device on its local network, Tailscale or
NetBird; it waits for the other device on the peer port (HALYARD_PEER_PORT,
47474 by default).

A code or ticket works once, and expires after --ttl. A wrong code guess
uses the code up.`,
		Example: `  # Device 1
  halyard pair --name phone
  # Device 2
  halyard pair 1234-5678 --name laptop

  # With a ticket
  halyard pair --ticket --name phone
  halyard pair halyard1:eyJ2IjoxLC... --name laptop`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			var p peers.Peer
			switch {
			case len(args) == 1 && isTicket(args[0]):
				p, err = e.PairTicket(cmd.Context(), args[0], name)
			case len(args) == 1:
				p, err = e.PairJoin(cmd.Context(), addr, args[0], name)
			case ticket:
				p, err = issueTicket(cmd.Context(), a, e, name, ttl)
			default:
				ln, lerr := e.Listen(cmd.Context(), addr)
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
	c.Flags().DurationVar(&ttl, "ttl", 5*time.Minute, "how long the code or ticket stays valid")
	c.Flags().BoolVar(&ticket, "ticket", false, "show a ticket (and halyard:// link) instead of a code")
	return c
}

func isTicket(s string) bool {
	return strings.HasPrefix(s, "halyard1:") || strings.HasPrefix(s, "halyard://")
}

// issueTicket shows a ticket and waits on the peer port until a device
// uses it. Sessions arriving meanwhile are declined.
func issueTicket(ctx context.Context, a *app, e *engine.Engine, name string, ttl time.Duration) (peers.Peer, error) {
	ln, err := e.Listen(ctx, fmt.Sprintf("lan:0.0.0.0:%d", e.PeerPort()))
	if err != nil {
		return peers.Peer{}, fmt.Errorf("cannot listen on port %d (is the daemon or the desktop app running? use its pairing instead): %w", e.PeerPort(), err)
	}
	it, err := e.IssueTicket(e.PeerPort(), name, ttl)
	if err != nil {
		ln.Close()
		return peers.Peer{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go e.Receive(ctx, ln, engine.ReceiveOptions{Accept: func(*manifest.Manifest, peers.Peer) bool { return false }})
	// Shown even with --json: the user must copy it.
	fmt.Fprintf(a.stderr, "Ticket (valid until %s, one use):\n%s\n\nOn the other device run: halyard pair <ticket>\nor open this link there: %s\n",
		it.Expires.Local().Format("15:04"), it.Ticket, it.Link)
	showQR(a, a.stderr, it.Link)
	select {
	case p, ok := <-it.Done:
		if !ok {
			return peers.Peer{}, errors.New("the ticket expired unused")
		}
		return p, nil
	case <-ctx.Done():
		return peers.Peer{}, ctx.Err()
	}
}
