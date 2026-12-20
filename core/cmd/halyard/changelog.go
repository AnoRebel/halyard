package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/AnoRebel/halyard/core/pkg/changelog"
)

var sectionTitles = []struct{ typ, title string }{
	{"added", "Added"}, {"changed", "Changed"}, {"deprecated", "Deprecated"},
	{"removed", "Removed"}, {"fixed", "Fixed"}, {"security", "Security"},
}

func newChangelog(a *app) *cobra.Command {
	var q changelog.Query
	cmd := &cobra.Command{
		Use:   "changelog",
		Short: "Show what changed between versions",
		Long: "Show the changelog built into this version of Halyard: every version, the steps users\n" +
			"must take (\"Action required\", listed first), and what was added, changed, or fixed.\n" +
			"Filters combine; --since and --until take versions such as 1.2.0 (Unreleased is newest).",
		Example: "  halyard changelog --since 1.2.0\n" +
			"  halyard changelog --actions\n" +
			"  halyard changelog --type fixed,security --component cli\n" +
			"  halyard changelog --search pairing --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := changelog.Embedded().Filter(q)
			if err != nil {
				return usagef("%v", err)
			}
			a.emit(c, func(w io.Writer) { printChangelog(w, c) })
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&q.Since, "since", "", "only versions newer than this one")
	f.StringVar(&q.Until, "until", "", "only versions up to and including this one")
	f.StringSliceVar(&q.Types, "type", nil, "only these kinds: added, changed, deprecated, removed, fixed, security, action")
	f.StringSliceVar(&q.Components, "component", nil, "only these components: cli, desktop, web, server, core")
	f.StringVar(&q.Search, "search", "", "only entries containing this text (any case)")
	f.BoolVar(&q.ActionsOnly, "actions", false, "only the steps users must take")
	return cmd
}

func printChangelog(w io.Writer, c changelog.Changelog) {
	if len(c.Versions) == 0 {
		fmt.Fprintln(w, "No changes match.")
		return
	}
	line := func(e changelog.Entry) {
		if e.Component != "" {
			fmt.Fprintf(w, "  - (%s) %s\n", e.Component, e.Text)
		} else {
			fmt.Fprintf(w, "  - %s\n", e.Text)
		}
	}
	for i, v := range c.Versions {
		if i > 0 {
			fmt.Fprintln(w)
		}
		title := v.Version
		if v.Date != "" {
			title += " (" + v.Date + ")"
		}
		fmt.Fprintln(w, title)
		fmt.Fprintln(w, strings.Repeat("=", len(title)))
		if len(v.Actions) > 0 {
			fmt.Fprintln(w, "Action required:")
			for _, e := range v.Actions {
				line(e)
			}
		}
		for _, s := range sectionTitles {
			first := true
			for _, e := range v.Entries {
				if e.Type != s.typ {
					continue
				}
				if first {
					fmt.Fprintln(w, s.title+":")
					first = false
				}
				line(e)
			}
		}
	}
}
