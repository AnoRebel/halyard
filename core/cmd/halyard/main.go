// Command halyard is the Halyard CLI and daemon.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"charm.land/fang/v2"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/spf13/cobra"
)

// Exit codes.
const (
	exitOK      = 0
	exitFailure = 1 // the operation failed (transfer, pairing, I/O)
	exitUsage   = 2 // bad flags/arguments or a confirmation is required
)

// usageError marks errors caused by how the command was invoked.
type usageError struct{ error }

func usagef(format string, a ...any) error { return usageError{fmt.Errorf(format, a...)} }

// app holds global flags and lazily opens the engine.
type app struct {
	stateDir   string
	jsonOut    bool
	fileStore  bool
	autoResume bool
	hidden     bool   // recv/daemon --hidden: not visible to unpaired devices
	anonymous  bool   // --anonymous: a throwaway identity, nothing kept
	noQR       bool   // --no-qr: print codes and links as text only
	server     string // rendezvous URL; "" = none
	token      string // its instance token
	stdout     io.Writer
	stderr     io.Writer
	stdin      *os.File
	notice     func() // tells about a newer release, once the command is done
}

// state returns the state directory: --state, else HALYARD_STATE, else
// <user config dir>/halyard. Resolved at run time so help text and generated
// docs do not contain the current user's paths.
func (a *app) state() string {
	if a.stateDir != "" {
		return a.stateDir
	}
	if d := os.Getenv("HALYARD_STATE"); d != "" {
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "halyard")
	}
	return ".halyard"
}

func (a *app) engine() (*engine.Engine, error) {
	cfg := engine.Config{StateDir: a.state(), FileKeyStore: a.fileStore,
		AutoResume: a.autoResume || os.Getenv("HALYARD_AUTO_RESUME") == "1", Hidden: a.hidden}
	cfg.Stats = &stats.Recorder{StateDir: a.state(), Store: openStats(a.state())}
	if a.anonymous { // its own temporary folder; the device's state is not touched
		cfg = engine.Config{Anonymous: true, Hidden: a.hidden,
			Stats: &stats.Recorder{StateDir: a.state(), Store: openStats(a.state())}} // kept only if the device includes anonymous runs
	}
	if p := os.Getenv("HALYARD_PEER_PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("HALYARD_PEER_PORT=%q is not a port number", p)
		}
		cfg.PeerPort = n
	}
	e, err := engine.New(cfg)
	if err != nil {
		return nil, err
	}
	if w := e.IdentityWarning(); w != "" && !a.jsonOut {
		fmt.Fprintln(a.stderr, "warning:", w)
	}
	// Environment defaults resolve here, not as flag defaults, so generated
	// docs never contain a machine's settings.
	if a.server == "" {
		a.server = os.Getenv("HALYARD_SERVER")
	}
	if a.token == "" {
		a.token = os.Getenv("HALYARD_SERVER_TOKEN")
	}
	if a.server != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := e.UseRendezvous(ctx, a.server, a.token); err != nil {
			e.Close()
			return nil, fmt.Errorf("cannot connect to the rendezvous server %s: %w", a.server, err)
		}
	}
	return e, nil
}

// emit prints v as one JSON object (--json) or runs human.
func (a *app) emit(v any, human func(w io.Writer)) {
	if a.jsonOut {
		enc := json.NewEncoder(a.stdout)
		enc.SetIndent("", "  ")
		enc.Encode(v)
		return
	}
	human(a.stdout)
}

func (a *app) progress(format string, args ...any) {
	if !a.jsonOut {
		fmt.Fprintf(a.stderr, format, args...)
	}
}

func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:   "halyard",
		Short: "Encrypted, resumable file and text transfer between your devices",
		Long: `Halyard sends files, folders, and text between paired devices.
Transfers are end-to-end encrypted by default, resume after interruptions,
and verify every byte before files appear at the destination.`,
		Example: `  # On the receiving device
  halyard pair
  halyard recv

  # On the sending device
  halyard pair 1234-5678
  halyard send --peer laptop ./photos`,
		SilenceUsage:     true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) { a.notice = a.noticeUpdate(cmd) },
	}
	pf := root.PersistentFlags()
	pf.StringVar(&a.stateDir, "state", "", "state directory (identity, peers, unfinished sessions); env HALYARD_STATE; default <user config dir>/halyard")
	pf.BoolVar(&a.jsonOut, "json", false, "print one JSON object with the result or error")
	pf.BoolVar(&a.noQR, "no-qr", false, "print codes and links as text only, without a QR code")
	pf.StringVar(&a.server, "server", "", "rendezvous server for internet transfers (hole punching, WebRTC, relay), e.g. wss://halyard.example.com/v1/ws (https://halyard.example.com: plain HTTPS only, for networks that block WebSockets); env HALYARD_SERVER")
	pf.StringVar(&a.token, "server-token", "", "instance token, if the server requires one; env HALYARD_SERVER_TOKEN")
	pf.BoolVar(&a.autoResume, "auto-resume", false, "keep retrying an unreachable recipient until a path returns, instead of failing; env HALYARD_AUTO_RESUME=1")
	pf.BoolVar(&a.fileStore, "file-key-store", os.Getenv("HALYARD_FILE_KEY_STORE") == "1", "keep the device key in a 0600 file instead of the OS keychain; env HALYARD_FILE_KEY_STORE=1")
	root.AddCommand(newSend(a), newRecv(a), newResume(a), newStatus(a), newPause(a), newCancel(a), newPriority(a), newLimits(a), newFiles(a), newPair(a), newDaemon(a), newPeers(a), newVersion(a), newUpdate(a), newChangelog(a), newDrop(a), newGrant(a), newShare(a), newRemote(a), newSync(a), newPlugin(a), newStats(a))
	root.AddCommand(helpTopics()...)
	return root
}

func run(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer) int {
	a := &app{stdout: stdout, stderr: stderr, stdin: stdin}
	root := newRoot(a)
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := fang.Execute(ctx, root,
		fang.WithVersion(version.Version),
		fang.WithNotifySignal(os.Interrupt, syscall.SIGTERM),
		fang.WithErrorHandler(func(w io.Writer, styles fang.Styles, err error) {
			if a.jsonOut {
				if errors.As(err, new(reportedError)) {
					return // the result, with its error, is already on stdout
				}
				json.NewEncoder(stdout).Encode(map[string]string{"error": err.Error()})
				return
			}
			fang.DefaultErrorHandler(w, styles, err)
		}))
	switch {
	case err == nil:
		if a.notice != nil {
			a.notice()
		}
		return exitOK
	case errors.As(err, new(usageError)) || isCobraUsage(err):
		return exitUsage
	}
	return exitFailure
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// openStats opens the device's statistics store: a JSON-lines file, or
// SQLite in builds with -tags sqlitestats (stats_sqlite.go).
var openStats = func(stateDir string) stats.Store { return stats.OpenJSONL(stateDir) }
