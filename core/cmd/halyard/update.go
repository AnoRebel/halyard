package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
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

	"github.com/AnoRebel/halyard/core/pkg/changelog"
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
	// Changes are the versions after Current up to Available, required
	// actions first, from the release's signed changelog; nil (with
	// ChangesProblem) when it didn't verify, since then it isn't shown.
	Changes        *changelog.Changelog `json:"changes,omitempty"`
	ChangesProblem string               `json:"changesProblem,omitempty"`
}

// needsConfirm: the update asks the user to do something, or what it asks
// can't be known because the changelog didn't verify.
func (r updateResult) needsConfirm() bool {
	if r.Changes == nil {
		return true
	}
	for _, v := range r.Changes.Versions {
		if len(v.Actions) > 0 {
			return true
		}
	}
	return false
}

// updateSource is where this build looks for a channel's releases.
type updateSource struct {
	client            *http.Client
	manifest, channel string
	pub               ed25519.PublicKey
}

func updateFrom(channel string) (updateSource, error) {
	manifest := updateManifest
	if m := os.Getenv("HALYARD_UPDATE_MANIFEST"); m != "" {
		manifest = m
	}
	if manifest == "" || updateKey == "" {
		return updateSource{}, errors.New("this build can't update itself; download a new version from the release page")
	}
	pub, err := update.ParsePublicKey(updateKey)
	if err != nil {
		return updateSource{}, err
	}
	return updateSource{pub: pub, channel: channel, manifest: strings.ReplaceAll(manifest, "{{channel}}", channel),
		client: &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
			ResponseHeaderTimeout: 30 * time.Second,
		}}}, nil
}

// look asks for a newer release and, if there is one, its verified changes.
func (s updateSource) look(ctx context.Context) (updateResult, update.Artifact, error) {
	r := updateResult{Current: version.Version, Channel: s.channel, ReleasePage: releasePage}
	m, err := update.Fetch(ctx, s.client, s.manifest)
	if err != nil {
		return r, update.Artifact{}, err
	}
	art, ok := m.Pick(runtime.GOOS, runtime.GOARCH)
	if ok && update.Newer(m.Version, version.Version) {
		if err := m.VerifyRelease(s.pub, update.CLI, s.channel, runtime.GOOS+"/"+runtime.GOARCH, art); err != nil {
			return r, update.Artifact{}, err
		}
		r.Available = m.Version
		if c, err := update.FetchChangelog(ctx, s.client, s.manifest, m, s.pub, update.CLI, s.channel); err != nil {
			r.ChangesProblem = err.Error()
		} else if rng, err := c.Filter(changelog.Query{Since: version.Version, Until: m.Version}); err != nil {
			r.ChangesProblem = err.Error()
		} else {
			r.Changes = &rng
		}
	}
	return r, art, nil
}

func newUpdate(a *app) *cobra.Command {
	var check, yes bool
	var channel string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update halyard to the newest release",
		Long: "Look for a newer release and install it in place of this binary. The release is\n" +
			"verified with Halyard's release key before anything is replaced; if verification or the\n" +
			"swap fails, the installed binary is left as it was. Copies installed by a package manager\n" +
			"are updated with that package manager instead (HALYARD_NO_SELF_UPDATE=1 opts out too).\n\n" +
			"It lists what changed since your version, steps you must take (\"Action required\") first.\n" +
			"When there are such steps, or the list couldn't be verified, it asks before installing;\n" +
			"--yes answers for scripts (without a terminal, or with --json, --yes is required).\n\n" +
			"Other commands look for a newer release at most once a day and mention it when they\n" +
			"finish, only in a terminal. HALYARD_NO_UPDATE_CHECK=1 turns that off.",
		Example: "  halyard update --check\n  halyard update\n  halyard update --yes --json\n  halyard update --channel beta",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if channel != "stable" && channel != "beta" {
				return usagef("--channel is stable or beta, not %q", channel)
			}
			src, err := updateFrom(channel)
			if err != nil {
				return err
			}
			client, manifest, pub := src.client, src.manifest, src.pub
			r, art, err := src.look(cmd.Context())
			if err != nil {
				return err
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
				if r.needsConfirm() && !yes {
					if !isTerminal(a.stdin) || a.jsonOut {
						a.emit(r, func(w io.Writer) { printUpdate(w, r) })
						return reportedError{usagef("this update needs confirmation (see the required actions above): add --yes")}
					}
					printUpdate(a.stdout, r)
					fmt.Fprintf(a.stderr, "Install halyard %s now? [y/N] ", r.Available)
					ans, _ := bufio.NewReader(a.stdin).ReadString('\n')
					if s := strings.ToLower(strings.TrimSpace(ans)); s != "y" && s != "yes" {
						return usagef("cancelled")
					}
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
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "install without asking, even when the update lists required actions")
	return cmd
}

func printUpdate(w io.Writer, r updateResult) {
	defer func() {
		if r.Available == "" || r.Updated {
			return
		}
		fmt.Fprintln(w)
		switch {
		case r.Changes != nil && len(r.Changes.Versions) > 0:
			printChangelog(w, *r.Changes)
		case r.Changes == nil:
			fmt.Fprintf(w, "The list of changes couldn't be verified (%s), so it isn't shown.\n", r.ChangesProblem)
		}
	}()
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
