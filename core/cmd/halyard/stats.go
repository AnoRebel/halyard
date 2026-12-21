package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/spf13/cobra"
)

// statsView is what `halyard stats --json` prints (the daemon's GET /v1/stats).
type statsView = daemon.Stats

func newStats(a *app) *cobra.Command {
	c := &cobra.Command{
		Use:   "stats",
		Short: "Show, export or clear this device's transfer statistics (off by default)",
		Long: `Statistics are kept only on this device, and only after "halyard stats on".
Each finished transfer adds one row: when it ran, direction, number of
recipients, bytes, chunks, duration, path, encryption mode, whether it was
anonymous, and the result. No file names, devices or content are recorded,
and nothing is ever sent anywhere. Anonymous transfers are recorded only with
"halyard stats on --include-anonymous".`,
		Example: `  halyard stats on
  halyard stats
  halyard stats export --format csv > transfers.csv
  halyard stats clear`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			v, err := loadStats(a)
			if err != nil {
				return err
			}
			a.emit(v, func(w io.Writer) {
				if !v.Settings.Enabled {
					fmt.Fprintln(w, `Statistics are off. Turn them on with "halyard stats on".`)
				}
				t := v.Totals
				fmt.Fprintf(w, "%d transfers (%d completed, %d failed); sent %s, received %s\n",
					t.Sessions, t.Completed, t.Failed, units.Format(t.Sent), units.Format(t.Received))
				rows := v.Rows
				if len(rows) > 10 {
					fmt.Fprintf(w, "Last 10 of %d:\n", len(rows))
					rows = rows[len(rows)-10:]
				}
				for _, r := range rows {
					anon := ""
					if r.Anonymous {
						anon = ", anonymous"
					}
					fmt.Fprintf(w, "  %s  %-7s %-9s %8s in %s over %s%s\n", r.End.Local().Format(time.DateTime), r.Direction, r.Result,
						units.Format(r.Bytes), (time.Duration(r.DurationMS) * time.Millisecond).Round(time.Millisecond), orDash(r.Path), anon)
				}
			})
			return nil
		},
	}
	var includeAnon bool
	on := &cobra.Command{
		Use:   "on",
		Short: "Start recording finished transfers on this device",
		Long: `Start recording each finished transfer on this device: when, direction,
size, duration, path, encryption mode and result. Never file names,
devices or content, and nothing leaves the device. Anonymous transfers are
left out unless --include-anonymous is given.`,
		Example: `  halyard stats on
  halyard stats on --include-anonymous`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return setStats(a, stats.Settings{Enabled: true, IncludeAnonymous: includeAnon})
		},
	}
	on.Flags().BoolVar(&includeAnon, "include-anonymous", false, "record anonymous transfers too (otherwise they leave no history)")
	off := &cobra.Command{
		Use:   "off",
		Short: "Stop recording (the rows kept so far stay until cleared)",
		Long: `Stop recording finished transfers. What was recorded so far stays until
"halyard stats clear" deletes it.`,
		Example: `  halyard stats off
  halyard stats off && halyard stats clear --yes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return setStats(a, stats.Settings{}) },
	}
	var format string
	export := &cobra.Command{
		Use:   "export",
		Short: "Print every recorded transfer as JSON or CSV",
		Long: `Print every recorded transfer, oldest first, as a JSON array (the default)
or as CSV with a header line. Times are in UTC.`,
		Example: `  halyard stats export > transfers.json
  halyard stats export --format csv > transfers.csv`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			v, err := loadStats(a)
			if err != nil {
				return err
			}
			switch format {
			case "json":
				a.jsonOut = true
				a.emit(v.Rows, nil)
				return nil
			case "csv":
				return stats.WriteCSV(a.stdout, v.Rows)
			}
			return usagef("--format must be json or csv")
		},
	}
	export.Flags().StringVar(&format, "format", "json", "json or csv")
	var yes bool
	clear := &cobra.Command{
		Use:   "clear",
		Short: "Delete every recorded transfer",
		Long: `Delete every recorded transfer from this device. It asks first; when not
run at a terminal (or with --json) it needs --yes.`,
		Example: `  halyard stats clear
  halyard stats clear --yes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes {
				if !isTerminal(a.stdin) || a.jsonOut {
					return usagef("clearing statistics needs confirmation: add --yes")
				}
				fmt.Fprint(a.stderr, "Delete all recorded transfer statistics? [y/N] ")
				ans, _ := bufio.NewReader(a.stdin).ReadString('\n')
				if s := strings.ToLower(strings.TrimSpace(ans)); s != "y" && s != "yes" {
					return usagef("cancelled")
				}
			}
			if err := openStats(a.state()).Clear(); err != nil {
				return err
			}
			a.progress("Statistics cleared.\n")
			return nil
		},
	}
	clear.Flags().BoolVar(&yes, "yes", false, "don't ask for confirmation")
	c.AddCommand(on, off, export, clear)
	return c
}

// Statistics are plain files in the state folder: no engine or daemon
// needed, so these commands work beside a running daemon.
func loadStats(a *app) (statsView, error) {
	s, err := stats.LoadSettings(a.state())
	if err != nil {
		return statsView{}, err
	}
	rows, err := openStats(a.state()).Rows()
	if err != nil {
		return statsView{}, err
	}
	return statsView{Settings: s, Totals: stats.Sum(rows), Rows: rows}, nil
}

func setStats(a *app, s stats.Settings) error {
	if err := stats.SaveSettings(a.state(), s); err != nil {
		return err
	}
	a.emit(s, func(w io.Writer) {
		switch {
		case !s.Enabled:
			fmt.Fprintln(w, `Statistics are off. Rows kept so far stay until "halyard stats clear".`)
		case s.IncludeAnonymous:
			fmt.Fprintln(w, "Statistics are on, anonymous transfers included. They stay on this device.")
		default:
			fmt.Fprintln(w, "Statistics are on (anonymous transfers are not recorded). They stay on this device.")
		}
	})
	return nil
}
