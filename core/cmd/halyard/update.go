package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/AnoRebel/halyard/core/pkg/update"
	"github.com/AnoRebel/halyard/core/pkg/version"
)

// Where updates come from, set by release builds with
// -ldflags "-X main.updateManifest=... -X main.updateKey=... -X main.releasePage=...".
// Empty in development builds, which then can't update themselves.
// updateManifest may contain {{channel}}; updateKey is the base64 release
// public key. HALYARD_UPDATE_MANIFEST points at another manifest (for
// trying an update locally); what it offers must still be signed with
// updateKey, which only a build can change.
var (
	updateManifest string
	updateKey      string
	releasePage    string
)

type updateResult struct {
	Current     string `json:"current"`
	Available   string `json:"available,omitempty"`
	Channel     string `json:"channel"`
	Updated     bool   `json:"updated"`
	SelfUpdate  bool   `json:"selfUpdate"`
	Reason      string `json:"reason,omitempty"` // why it can't update itself
	ReleasePage string `json:"releasePage,omitempty"`
}

func newUpdate(a *app) *cobra.Command {
	var check bool
	var channel string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update halyard to the newest release",
		Long: "Look for a newer release and install it in place of this binary. The release is\n" +
			"verified with Halyard's release key before anything is replaced; if verification or the\n" +
			"swap fails, the installed binary is left as it was. Copies installed by a package manager\n" +
			"are updated with that package manager instead (HALYARD_NO_SELF_UPDATE=1 opts out too).",
		Example: "  halyard update --check\n  halyard update\n  halyard update --channel beta",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if channel != "stable" && channel != "beta" {
				return usagef("--channel is stable or beta, not %q", channel)
			}
			manifest := updateManifest
			if m := os.Getenv("HALYARD_UPDATE_MANIFEST"); m != "" {
				manifest = m
			}
			if manifest == "" || updateKey == "" {
				return errors.New("this build can't update itself; download a new version from the release page")
			}
			pub, err := update.ParsePublicKey(updateKey)
			if err != nil {
				return err
			}
			manifest = strings.ReplaceAll(manifest, "{{channel}}", channel)
			client := &http.Client{Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
				ResponseHeaderTimeout: 30 * time.Second,
			}}
			m, err := update.Fetch(cmd.Context(), client, manifest)
			if err != nil {
				return err
			}
			r := updateResult{Current: version.Version, Channel: channel, ReleasePage: releasePage}
			art, ok := m.Pick(runtime.GOOS, runtime.GOARCH)
			if ok && update.Newer(m.Version, version.Version) {
				r.Available = m.Version
			}
			exe, err := os.Executable()
			if err == nil {
				exe, err = filepath.EvalSymlinks(exe)
			}
			if err != nil {
				r.Reason = "can't locate this binary"
			} else {
				r.SelfUpdate, r.Reason = update.SelfUpdatable(exe)
			}
			if !check && r.Available != "" {
				if !r.SelfUpdate {
					a.emit(r, func(w io.Writer) { printUpdate(w, r) })
					return fmt.Errorf("can't update this copy: %s", r.Reason)
				}
				if err := update.Apply(cmd.Context(), client, manifest, art, pub, exe); err != nil {
					return fmt.Errorf("the update was not installed: %w", err)
				}
				r.Updated = true
			}
			a.emit(r, func(w io.Writer) { printUpdate(w, r) })
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only report whether a newer release exists")
	cmd.Flags().StringVar(&channel, "channel", "stable", "release channel: stable or beta")
	return cmd
}

func printUpdate(w io.Writer, r updateResult) {
	switch {
	case r.Updated:
		fmt.Fprintf(w, "Updated halyard %s → %s.\n", r.Current, r.Available)
	case r.Available == "":
		fmt.Fprintf(w, "halyard %s is the newest %s release.\n", r.Current, r.Channel)
	case !r.SelfUpdate:
		fmt.Fprintf(w, "halyard %s is available (you have %s). This copy can't update itself: %s.\n", r.Available, r.Current, r.Reason)
		if r.ReleasePage != "" {
			fmt.Fprintf(w, "Download it from %s\n", r.ReleasePage)
		}
	default:
		fmt.Fprintf(w, "halyard %s is available (you have %s). Run `halyard update` to install it.\n", r.Available, r.Current)
	}
}
