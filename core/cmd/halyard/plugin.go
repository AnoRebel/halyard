package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/spf13/cobra"
)

// Plugin commands go through a running daemon (so its plugins start and
// stop at once) or, with none, change the plugin store directly; the
// next Halyard process loads them.

// pluginDo runs viaDaemon on a running daemon, or direct on the store.
func pluginDo(ctx context.Context, a *app, viaDaemon func(*daemon.Client) (plugin.Info, error), direct func(*plugin.Store) (plugin.Info, error)) (plugin.Info, error) {
	c, err := a.client(ctx)
	if err != nil {
		return plugin.Info{}, err
	}
	if c != nil {
		return viaDaemon(c)
	}
	return direct(plugin.OpenStore(a.state()))
}

func pluginState(in plugin.Info) string {
	switch {
	case in.Enabled:
		return "on"
	case len(in.Pending) > 0:
		return "waiting for approval"
	case in.Error != "":
		return "off: " + in.Error
	}
	return "off"
}

func printPlugin(w io.Writer, in plugin.Info) {
	fmt.Fprintf(w, "%s %s: %s\n", in.Name, in.Version, pluginState(in))
	if in.Description != "" {
		fmt.Fprintf(w, "  %s\n", in.Description)
	}
	fmt.Fprintf(w, "  publisher %s\n", in.Fingerprint)
	if len(in.Approved) > 0 {
		fmt.Fprintf(w, "  allowed:   %s\n", strings.Join(in.Approved, ", "))
	}
	if len(in.Pending) > 0 {
		fmt.Fprintf(w, "  asks for:  %s\n  approve with: halyard plugin approve %s\n", strings.Join(in.Pending, ", "), in.Name)
	}
	if in.Staged != nil {
		fmt.Fprintf(w, "  update %s waits for approval\n", in.Staged.Version)
	}
}

func newPlugin(a *app) *cobra.Command {
	c := &cobra.Command{
		Use:   "plugin",
		Short: "Install and manage plugins",
		Long: `Plugins add discovery sources, transports, storage, accept checks, manifest
transforms and post-transfer hooks. Each runs in a WebAssembly sandbox with
no access to files, the network or other plugins beyond the capabilities
it asks for and you approve.

A plugin is a folder with plugin.json (name, version, publisher key,
capabilities, the SHA-256 of plugin.wasm), plugin.json.sig and
plugin.wasm. Installing checks the signature and pins the publisher: an
update signed by another key is refused. A new plugin stays off until
you approve what it asks for; an update that asks for more waits for
approval too, and the old version keeps running.

A plugin that crashes, hangs or answers badly is restarted; after three
faults in a row it is turned off. Its log lines and faults go to
<state>/plugins/audit.log.`,
		Example: `  halyard plugin install ./peerlist
  halyard plugin approve peerlist
  halyard plugin list
  halyard plugin disable peerlist`,
	}
	install := &cobra.Command{
		Use:   "install DIR",
		Short: "Install the plugin in a package folder (off until approved)",
		Long: `Check DIR's signature and install the plugin it holds. It stays off and
shows what it asks for; turn it on with "halyard plugin approve NAME".`,
		Example: `  halyard plugin install ./peerlist`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			in, err := pluginDo(cmd.Context(), a,
				func(c *daemon.Client) (plugin.Info, error) { return c.InstallPlugin(cmd.Context(), dir) },
				func(s *plugin.Store) (plugin.Info, error) {
					p, err := plugin.ReadPackage(dir)
					if err != nil {
						return plugin.Info{}, err
					}
					return s.Install(p)
				})
			return a.emitPlugin(in, err)
		},
	}
	update := &cobra.Command{
		Use:   "update NAME DIR",
		Short: "Install a newer version signed by the same publisher",
		Long: `Install the newer version of NAME in DIR. It must be signed by the
publisher that signed the installed one. If it asks for nothing new, it
replaces the running version; otherwise it waits for approval and the old
version keeps running.`,
		Example: `  halyard plugin update peerlist ./peerlist-1.1.0`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := filepath.Abs(args[1])
			if err != nil {
				return err
			}
			in, err := pluginDo(cmd.Context(), a,
				func(c *daemon.Client) (plugin.Info, error) { return c.UpdatePlugin(cmd.Context(), args[0], dir) },
				func(s *plugin.Store) (plugin.Info, error) {
					p, err := plugin.ReadPackage(dir)
					if err != nil {
						return plugin.Info{}, err
					}
					if p.Manifest.Name != args[0] {
						return plugin.Info{}, usagef("the package in %s is %s, not %s", dir, p.Manifest.Name, args[0])
					}
					return s.Update(p)
				})
			return a.emitPlugin(in, err)
		},
	}
	approve := &cobra.Command{
		Use:   "approve NAME",
		Short: "Allow what a plugin asks for and turn it on",
		Long: `Allow every capability NAME asks for (shown by install and list) and turn
it on. For a staged update, this switches to the new version.`,
		Example: `  halyard plugin approve peerlist`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in, err := pluginDo(cmd.Context(), a,
				func(c *daemon.Client) (plugin.Info, error) { return c.ApprovePlugin(cmd.Context(), args[0]) },
				func(s *plugin.Store) (plugin.Info, error) { return s.Approve(args[0]) })
			return a.emitPlugin(in, err)
		},
	}
	set := func(on bool) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			in, err := pluginDo(cmd.Context(), a,
				func(c *daemon.Client) (plugin.Info, error) { return c.SetPlugin(cmd.Context(), args[0], on) },
				func(s *plugin.Store) (plugin.Info, error) { return s.SetEnabled(args[0], on, "") })
			return a.emitPlugin(in, err)
		}
	}
	enable := &cobra.Command{
		Use:     "enable NAME",
		Short:   "Turn a plugin on",
		Long:    `Turn NAME on. Everything it asks for must already be approved.`,
		Example: `  halyard plugin enable peerlist`,
		Args:    cobra.ExactArgs(1),
		RunE:    set(true),
	}
	disable := &cobra.Command{
		Use:     "disable NAME",
		Short:   "Turn a plugin off",
		Long:    `Turn NAME off. It stays installed, with its data and approvals.`,
		Example: `  halyard plugin disable peerlist`,
		Args:    cobra.ExactArgs(1),
		RunE:    set(false),
	}
	remove := &cobra.Command{
		Use:     "remove NAME",
		Short:   "Uninstall a plugin and delete its data",
		Long:    `Stop NAME and delete it, with its stored data and approvals.`,
		Example: `  halyard plugin remove peerlist`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client(cmd.Context())
			if err != nil {
				return err
			}
			if c != nil {
				err = c.RemovePlugin(cmd.Context(), args[0])
			} else {
				err = plugin.OpenStore(a.state()).Remove(args[0])
			}
			if err != nil {
				return usageError{err}
			}
			a.emit(map[string]string{"removed": args[0]}, func(w io.Writer) { fmt.Fprintln(w, "removed", args[0]) })
			return nil
		},
	}
	list := &cobra.Command{
		Use:     "list",
		Short:   "List installed plugins, their state and capabilities",
		Long:    `List every installed plugin: version, state, publisher fingerprint, and what it may do or asks for.`,
		Example: `  halyard plugin list`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client(cmd.Context())
			if err != nil {
				return err
			}
			var ins []plugin.Info
			if c != nil {
				ins, err = c.Plugins(cmd.Context())
			} else {
				ins, err = plugin.OpenStore(a.state()).List()
			}
			if err != nil {
				return err
			}
			if ins == nil {
				ins = []plugin.Info{}
			}
			a.emit(daemon.PluginList{Plugins: ins}, func(w io.Writer) {
				if len(ins) == 0 {
					fmt.Fprintln(w, `no plugins installed (see "halyard plugin install --help")`)
					return
				}
				tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "NAME\tVERSION\tSTATE\tPUBLISHER")
				for _, in := range ins {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", in.Name, in.Version, pluginState(in), in.Fingerprint)
				}
				tw.Flush()
			})
			return nil
		},
	}
	c.AddCommand(install, update, approve, enable, disable, remove, list)
	return c
}

func (a *app) emitPlugin(in plugin.Info, err error) error {
	if err != nil {
		return usageError{err}
	}
	a.emit(in, func(w io.Writer) { printPlugin(w, in) })
	return nil
}
