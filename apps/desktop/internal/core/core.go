// Package core gives the desktop app its transfer engine: the running
// `halyard daemon` when there is one, or an engine started in-process that
// serves the same local API, so the CLI and other clients share its sessions
// (one process per state directory, see engine.StateInUseError).
package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
)

// Modes Start can end up in.
const (
	ModeAttached  = "attached"   // using a running `halyard daemon`
	ModeInProcess = "in-process" // this app runs the engine and serves the API
)

// Core is the desktop app's handle on sessions. The window reaches it
// through Service; every call goes through the daemon API in both modes.
type Core struct {
	*daemon.Client
	Mode     string
	StateDir string
	stop     func() // in-process only
}

// DefaultStateDir is the CLI's default: HALYARD_STATE, or <config>/halyard.
func DefaultStateDir() (string, error) {
	if d := os.Getenv("HALYARD_STATE"); d != "" {
		return d, nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "halyard"), nil
}

// Start attaches to the daemon for stateDir, or starts the engine here.
func Start(ctx context.Context, stateDir string, cfg engine.Config) (*Core, error) {
	if c, err := daemon.Connect(ctx, stateDir); err == nil {
		return &Core{Client: c, Mode: ModeAttached, StateDir: stateDir, stop: func() {}}, nil
	} else if !errors.Is(err, daemon.ErrNotRunning) {
		return nil, err
	}

	cfg.StateDir = stateDir
	e, err := engine.New(cfg)
	if err != nil {
		return nil, err // StateInUseError if another process holds it but serves no API
	}
	ln, info, err := daemon.Listen(daemon.DefaultEndpoint(stateDir), false)
	if err != nil {
		e.Close()
		return nil, fmt.Errorf("serving the local API: %w", err)
	}
	sctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- daemon.Serve(sctx, e, ln, info) }()
	stop := func() {
		cancel()
		<-served
		e.Close()
	}

	// Serve writes the token and address files; wait for the API to answer.
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := daemon.Connect(ctx, stateDir)
		if err == nil {
			return &Core{Client: c, Mode: ModeInProcess, StateDir: stateDir, stop: stop}, nil
		}
		if time.Now().After(deadline) {
			stop()
			return nil, fmt.Errorf("the in-process API did not start: %w", err)
		}
		select {
		case err := <-served: // Serve has returned: don't wait on it again
			cancel()
			e.Close()
			return nil, fmt.Errorf("serving the local API: %w", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Close stops an in-process engine (sessions stay resumable); an attached
// daemon keeps running.
func (c *Core) Close() { c.stop() }
