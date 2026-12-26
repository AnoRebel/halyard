// Package core gives the desktop app its transfer engine: the running
// `halyard daemon` when there is one, or an engine started in-process that
// serves the same local API, so the CLI and other clients share its sessions
// (one process per state directory, see engine.StateInUseError).
package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/stats"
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

	mu         sync.Mutex
	receiveErr string // in-process: why this app is not receiving
}

// ReceiveError says why an in-process engine is not receiving ("" when it
// is, or when attached: the daemon receives).
func (c *Core) ReceiveError() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.receiveErr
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
	if cfg.Stats == nil { // records only once the user turns statistics on
		cfg.Stats = &stats.Recorder{StateDir: stateDir, Store: stats.OpenJSONL(stateDir)}
	}
	e, err := engine.New(cfg)
	if err != nil {
		return nil, err // StateInUseError if another process holds it but serves no API
	}
	endpoint := daemon.DefaultEndpoint(stateDir)
	if runtime.GOOS == "ios" {
		// An app's folder there is longer than the 104 bytes a socket's path
		// may have. platform_ios.go makes the state folder the current one.
		endpoint = "unix:daemon.sock"
	}
	ln, info, err := daemon.Listen(endpoint, false)
	if err != nil {
		e.Close()
		return nil, fmt.Errorf("serving the local API: %w", err)
	}
	sctx, cancel := context.WithCancel(context.Background())
	served, received := make(chan error, 1), make(chan struct{})
	core := &Core{Mode: ModeInProcess, StateDir: stateDir}
	go func() { served <- daemon.Serve(sctx, e, ln, info) }()
	go func() {
		defer close(received)
		if err := daemon.Receive(sctx, e); err != nil && sctx.Err() == nil {
			log.Printf("not receiving: %v", err)
			core.mu.Lock()
			core.receiveErr = err.Error()
			core.mu.Unlock()
		}
	}()
	stop := func() {
		cancel()
		<-served
		<-received
		e.Close()
	}

	// Serve writes the token and address files; wait for the API to answer.
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := daemon.Connect(ctx, stateDir)
		if err == nil {
			core.Client, core.stop = c, stop
			return core, nil
		}
		if time.Now().After(deadline) {
			stop()
			return nil, fmt.Errorf("the in-process API did not start: %w", err)
		}
		select {
		case err := <-served: // Serve has returned: don't wait on it again
			cancel()
			<-received
			e.Close()
			return nil, fmt.Errorf("serving the local API: %w", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Close stops an in-process engine (sessions stay resumable); an attached
// daemon keeps running.
func (c *Core) Close() { c.stop() }
