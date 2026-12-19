package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/spf13/cobra"
)

func newPeers(a *app) *cobra.Command {
	var (
		sources []string
		wait    time.Duration
	)
	c := &cobra.Command{
		Use:   "peers",
		Short: "List paired and discovered devices with where they were found",
		Long: `List paired devices and devices found nearby, each with the sources it was
found on:

  lan        this network, by mDNS (browsed for --wait)
  tailscale  your tailnet (Tailscale or Headscale), via the tailscale CLI
  netbird    your NetBird network (cloud or self-hosted), via the netbird CLI
  manual     an address saved when pairing

Tailscale and NetBird devices are listed only if Halyard answers on them
(port 47474, or HALYARD_PEER_PORT). A device found on several sources is
listed once with all of them. Send over one source with
"halyard send --peer NAME --source SOURCE", or to every paired device on a
source with "--peer @SOURCE".`,
		Example: `  halyard peers
  halyard peers --source tailscale --source netbird
  halyard peers --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			ps, err := e.Peers(cmd.Context(), engine.PeersOptions{Sources: sources, LANWait: wait})
			if err != nil {
				return usageError{err}
			}
			if ps == nil {
				ps = []engine.PeerView{}
			}
			a.emit(ps, func(w io.Writer) { printPeers(w, ps) })
			return nil
		},
	}
	c.Flags().StringArrayVar(&sources, "source", nil, "only this source: lan, tailscale, netbird, or manual (repeatable)")
	c.Flags().DurationVar(&wait, "wait", engine.DefaultLANWait, "how long to look for devices on this network")
	return c
}

func printPeers(w io.Writer, ps []engine.PeerView) {
	if len(ps) == 0 {
		fmt.Fprintln(w, "No devices found. Pair one with: halyard pair")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tDEVICE\tPAIRED\tSOURCES\tADDRESSES")
	for _, p := range ps {
		paired := "no"
		if p.Paired {
			paired = "yes"
		}
		var addrs []string
		for _, ep := range p.Endpoints {
			addrs = append(addrs, ep.String())
		}
		name := p.Name
		if name == "" {
			name = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", name, identity.Display(p.ID)[:9], paired,
			orDash(strings.Join(p.Sources, ",")), orDash(strings.Join(addrs, " ")))
	}
	tw.Flush()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
