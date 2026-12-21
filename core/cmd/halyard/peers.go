package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/spf13/cobra"
)

func newPeers(a *app) *cobra.Command {
	var (
		sources   []string
		wait      time.Duration
		test      string
		noLatency bool
		history   string
	)
	c := &cobra.Command{
		Use:   "peers",
		Short: "List paired and discovered devices, their connections and how fast each is",
		Long: `List paired devices and devices found nearby, each with the sources it was
found on:

  lan        this network, by mDNS (browsed for --wait)
  tailscale  your tailnet (Tailscale or Headscale), via the tailscale CLI
  netbird    your NetBird network (cloud or self-hosted), via the netbird CLI
  manual     an address saved when pairing

Tailscale and NetBird devices are listed only if Halyard answers on them
(port 47474, or HALYARD_PEER_PORT). A device found on several sources is
listed once with all of them.

Each paired device's connections follow: one per source, plus punched and
relay with --server. Their latency is measured as they are listed (a few
small packets; turn off with --no-latency or HALYARD_AUTO_LATENCY=0).
--test runs a short speed test too (up to 32 MiB or 3 seconds per
connection, one connection at a time): on every paired device, on --test=NAME, or
on one connection with --test=NAME@CONNECTION. HALYARD_AUTO_SPEEDTEST=1 tests speed
on every listing. A device allows one speed test per connection every 30
seconds.

--history=NAME shows a paired device's kept results instead: the last 50
tests per connection (each listing's latency counts as one), oldest first.

Send over one connection with "halyard send --peer NAME --via CONNECTION",
over one source with "--source SOURCE", or to every paired device on a
source with "--peer @SOURCE".`,
		Example: `  halyard peers
  halyard peers --test
  halyard peers --test=laptop@tailscale
  halyard peers --history=laptop
  halyard peers --source tailscale --source netbird --no-latency
  halyard peers --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			testName, testConn, _ := strings.Cut(test, "@")
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			if history != "" {
				h, err := e.History(history)
				if err != nil {
					return usageError{err}
				}
				if h == nil {
					h = []engine.HistoryEntry{} // JSON: [], not null
				}
				a.emit(h, func(w io.Writer) { printHistory(w, h) })
				return nil
			}
			ps, err := e.Peers(cmd.Context(), engine.PeersOptions{Sources: sources, LANWait: wait})
			if err != nil {
				return usageError{err}
			}
			latency := !noLatency && !envOff("HALYARD_AUTO_LATENCY")
			autoSpeed := os.Getenv("HALYARD_AUTO_SPEEDTEST") == "1"
			out := make([]engine.PeerConnections, 0, len(ps))
			found := test == "" || testName == "*"
			for _, v := range ps {
				tested := v.Paired && (testName == "*" || (testName != "" && (testName == v.Name || strings.HasPrefix(v.ID, strings.ReplaceAll(testName, "-", "")))))
				found = found || tested
				conn := ""
				if tested {
					conn = testConn
				}
				o, err := e.WithConnections(cmd.Context(), v, conn, latency, autoSpeed || tested)
				if err != nil {
					return usageError{err}
				}
				out = append(out, o)
			}
			if !found {
				return usagef("no paired device %q to test", testName)
			}
			a.emit(out, func(w io.Writer) { printPeers(w, out) })
			return nil
		},
	}
	c.Flags().StringArrayVar(&sources, "source", nil, "only this source: lan, tailscale, netbird, manual, or plugin:NAME for a discovery plugin (repeatable)")
	c.Flags().DurationVar(&wait, "wait", engine.DefaultLANWait, "how long to look for devices on this network")
	c.Flags().StringVar(&test, "test", "", "also test speed: every paired device, or =NAME, or =NAME@CONNECTION")
	c.Flags().Lookup("test").NoOptDefVal = "*"
	c.Flags().StringVar(&history, "history", "", "show a paired device's kept test results instead of listing")
	c.Flags().BoolVar(&noLatency, "no-latency", false, "don't measure latency while listing (env HALYARD_AUTO_LATENCY=0)")
	var yes bool
	remove := &cobra.Command{
		Use:   "remove NAME",
		Short: "Unpair a device",
		Long: `Unpair a device: this device stops trusting it. Its folder grants are
revoked, its sync pairs are removed (the folders' files stay) and its test
history is deleted. The other device isn't told; it can no longer send to
you or use your folders until you pair again.

It asks first; when not run at a terminal (or with --json) it needs --yes.`,
		Example: `  halyard peers remove laptop
  halyard peers remove laptop --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			defer e.Close()
			p, err := e.Paired().Find(args[0])
			if err != nil {
				return usageError{err}
			}
			name := p.Name
			if name == "" {
				name = identity.Display(p.ID)[:9]
			}
			if !yes {
				if !isTerminal(a.stdin) || a.jsonOut {
					return usagef("unpairing needs confirmation: add --yes")
				}
				fmt.Fprintf(a.stderr, "Unpair %s? It can no longer send to you or use your folders. [y/N] ", name)
				ans, _ := bufio.NewReader(a.stdin).ReadString('\n')
				if s := strings.ToLower(strings.TrimSpace(ans)); s != "y" && s != "yes" {
					return usagef("cancelled")
				}
			}
			if err := e.RemovePeer(p.ID); err != nil {
				return err
			}
			a.progress("Unpaired %s.\n", name)
			return nil
		},
	}
	remove.Flags().BoolVar(&yes, "yes", false, "don't ask for confirmation")
	c.AddCommand(remove)
	return c
}

func envOff(name string) bool {
	switch strings.ToLower(os.Getenv(name)) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

func printPeers(w io.Writer, ps []engine.PeerConnections) {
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
		for _, c := range p.Connections {
			fmt.Fprintf(tw, "  %s\t%s\t\t\t\n", c.Name, connSummary(c))
		}
	}
	tw.Flush()
}

func printHistory(w io.Writer, h []engine.HistoryEntry) {
	if len(h) == 0 {
		fmt.Fprintln(w, "No results kept yet. Test with: halyard peers --test=NAME")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "WHEN\tCONNECTION\tLATENCY\tSPEED")
	for _, e := range h {
		speed := "-"
		if e.BytesPerS > 0 {
			speed = units.Format(int64(e.BytesPerS)) + "/s"
		}
		fmt.Fprintf(tw, "%s\t%s\t%.1f ms\t%s\n", e.At.Local().Format("2006-01-02 15:04:05"), e.Connection, e.LatencyMs, speed)
	}
	tw.Flush()
}

// connSummary is "1.2 ms ±0.3, 85 MB/s", "unreachable: …" or "not measured".
func connSummary(c engine.Connection) string {
	switch m := c.Measurement; {
	case c.Error != "":
		return "unreachable: " + c.Error
	case m == nil:
		return "not measured"
	case m.BytesPerS > 0:
		return fmt.Sprintf("%.1f ms ±%.1f, %s/s", m.LatencyMs, m.SpreadMs, units.Format(int64(m.BytesPerS)))
	default:
		return fmt.Sprintf("%.1f ms ±%.1f", m.LatencyMs, m.SpreadMs)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
