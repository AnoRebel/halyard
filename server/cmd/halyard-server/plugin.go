package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/server/internal/config"
)

const pluginUsage = `usage: halyard-server plugin COMMAND [ARG]

  list                show installed plugins
  install DIR         install the plugin in DIR (plugin.json, plugin.json.sig,
                      plugin.wasm); it stays off until approved
  update DIR          install a newer version signed by the same publisher
  approve NAME        grant what NAME asks for and turn it on
  enable NAME         turn on (everything it asks for must be approved)
  disable NAME        turn off
  remove NAME         uninstall, with its data

Plugins live under data_dir/plugins and load when the server starts with
[plugins] enabled = true; restart the server after a change.
Flags: -config FILE (env HALYARD_SERVER_CONFIG), -data_dir DIR.
`

func pluginCmd(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("halyard-server plugin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, pluginUsage) }
	path := fs.String("config", getenv("HALYARD_SERVER_CONFIG"), "TOML configuration file")
	dataDir := fs.String("data_dir", "", "overrides the data_dir setting")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	flags := map[string]string{}
	if *dataDir != "" {
		flags["data_dir"] = *dataDir
	}
	cfg, err := config.Load(*path, getenv, flags)
	if err != nil {
		fmt.Fprintln(stderr, "halyard-server: invalid configuration:", err)
		return 2
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return 2
	}
	cmd, arg := rest[0], ""
	if len(rest) > 1 {
		arg = rest[1]
	}
	if cmd != "list" && arg == "" {
		fs.Usage()
		return 2
	}
	st := plugin.OpenStore(cfg.DataDir)
	var in plugin.Info
	switch cmd {
	case "list":
		ins, err := st.List()
		if err != nil {
			break
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tVERSION\tSTATE\tPUBLISHER\tCAPABILITIES")
		for _, in := range ins {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", in.Name, in.Version, state(in), in.Fingerprint, strings.Join(in.Approved, " "))
		}
		tw.Flush()
		return 0
	case "install", "update":
		var p *plugin.Package
		if p, err = plugin.ReadPackage(arg); err == nil {
			if cmd == "install" {
				in, err = st.Install(p)
			} else {
				in, err = st.Update(p)
			}
		}
	case "approve":
		in, err = st.Approve(arg)
	case "enable", "disable":
		in, err = st.SetEnabled(arg, cmd == "enable", "")
	case "remove":
		if err = st.Remove(arg); err == nil {
			fmt.Fprintln(stdout, "removed", arg)
			return 0
		}
	default:
		fs.Usage()
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, "halyard-server plugin:", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s %s: %s\npublisher %s\n", in.Name, in.Version, state(in), in.Fingerprint)
	if len(in.Pending) > 0 {
		fmt.Fprintf(stdout, "asks for: %s\napprove with: halyard-server plugin approve %s\n", strings.Join(in.Pending, ", "), in.Name)
	}
	return 0
}

func state(in plugin.Info) string {
	switch {
	case in.Enabled:
		return "on"
	case len(in.Pending) > 0:
		return "waiting for approval"
	case in.Error != "":
		return "off (" + in.Error + ")"
	}
	return "off"
}
