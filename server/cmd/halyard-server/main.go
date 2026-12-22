// Command halyard-server is the Halyard rendezvous, signaling, and relay
// server, and hosts the web app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/AnoRebel/halyard/server/internal/advisory"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/server"
	"github.com/AnoRebel/halyard/server/internal/store"
	"github.com/AnoRebel/halyard/server/internal/stunsrv"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

// run is main without process globals, for tests. Exit codes: 0 ok, 1
// runtime error, 2 invalid flags or configuration.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "plugin" {
		return pluginCmd(args[1:], getenv, stdout, stderr)
	}
	fs := flag.NewFlagSet("halyard-server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", getenv("HALYARD_SERVER_CONFIG"), "TOML configuration file (env HALYARD_SERVER_CONFIG)")
	check := fs.Bool("check-config", false, "validate the configuration, print it (tokens hidden), and exit")
	showVersion := fs.Bool("version", false, "print the version and exit")
	set := map[string]*string{}
	for _, k := range []string{"profile", "listen", "stun_listen", "data_dir", "web_dir", "docs_dir"} {
		set[k] = fs.String(k, "", "overrides the "+k+" setting (env "+config.EnvPrefix+upper(k)+")")
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, "halyard-server", version.Version)
		return 0
	}
	flags := map[string]string{}
	fs.Visit(func(f *flag.Flag) {
		if p, ok := set[f.Name]; ok {
			flags[f.Name] = *p
		}
	})
	cfg, err := config.Load(*path, getenv, flags)
	if err != nil {
		fmt.Fprintln(stderr, "halyard-server: invalid configuration:", err)
		return 2
	}
	if *check {
		fmt.Fprintf(stdout, "# configuration OK (profile %s)\n%s", cfg.Profile, cfg.Redacted().TOML())
		return 0
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, cfg, log); err != nil {
		log.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

func upper(k string) string {
	b := []byte(k)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

// updateManifest is where releases are announced, set by release builds
// with -ldflags "-X main.updateManifest=..." (may contain {{channel}});
// HALYARD_UPDATE_MANIFEST overrides it. Used only by advisory_check.
var updateManifest string

// serve runs the HTTP server until ctx ends.
func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	s := server.New(cfg, st, log)
	if cfg.Plugins.Enabled {
		m := plugin.NewManager(plugin.OpenStore(cfg.DataDir))
		m.Logf = func(format string, a ...any) { log.Warn(fmt.Sprintf(format, a...)) }
		m.Start(ctx)
		s.Hub.SetPlugins(m)
		names := []string{}
		for _, in := range m.Registry.With("", "") {
			names = append(names, in.Name)
		}
		log.Info("plugins loaded", "plugins", strings.Join(names, ", "))
	}
	if cfg.AdvisoryCheck {
		m := updateManifest
		if e := os.Getenv("HALYARD_UPDATE_MANIFEST"); e != "" {
			m = e
		}
		if m == "" {
			log.Warn("advisory_check is on, but this build doesn't know where releases are announced")
		} else {
			s.Advisory = advisory.New(strings.ReplaceAll(m, "{{channel}}", cfg.AdvisoryChannel), version.Version, log)
			go s.Advisory.Run(ctx, 10*time.Second, 24*time.Hour)
		}
	}
	defer s.Hub.Close()
	go s.Hub.Run(ctx)
	errc := make(chan error, 2)
	if cfg.STUNListen != "" {
		pc, err := net.ListenPacket("udp", cfg.STUNListen)
		if err != nil {
			return fmt.Errorf("stun_listen: %w", err)
		}
		go func() {
			if err := stunsrv.Serve(ctx, pc); err != nil {
				errc <- fmt.Errorf("stun: %w", err)
			}
		}()
	}
	if cfg.Stats.MetricsListen != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", s.Hub.MetricsHandler(cfg.Stats.MetricsToken))
		msrv := &http.Server{Addr: cfg.Stats.MetricsListen, Handler: mux, ReadHeaderTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
		go func() {
			if err := msrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errc <- fmt.Errorf("metrics_listen: %w", err)
			}
		}()
		defer msrv.Close()
		log.Info("metrics listening", "addr", cfg.Stats.MetricsListen)
	}
	// No WriteTimeout: WebSockets, long polls and drop transfers run long.
	// Responses that could hold shared state set their own write deadline.
	srv := &http.Server{Addr: cfg.Listen, Handler: s, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("halyard-server listening", "addr", cfg.Listen, "profile", cfg.Profile, "version", version.Version)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
