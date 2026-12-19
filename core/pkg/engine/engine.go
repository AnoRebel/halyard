// Package engine is the embeddable Halyard transfer engine. The CLI, the
// daemon, the desktop app, and future mobile apps each create their own
// Engine; there is no package-level state.
package engine

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/chunkcodec"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Config configures an Engine.
type Config struct {
	// StateDir holds identity fallback files, peers, and session state. Required.
	StateDir string
	// FileKeyStore keeps the device key in a 0600 file instead of the OS
	// keychain.
	FileKeyStore bool
	// Transport connects peers; defaults to transport.Loopback.
	Transport transport.Transport
	// Chunking overrides chunk.Default (tests use small chunks).
	Chunking chunk.Params
}

// Engine is one running instance of the transfer engine.
type Engine struct {
	cfg      Config
	id       identity.Identity
	warning  string
	peers    *peers.Store
	codec    *chunkcodec.Codec
	tr       transport.Transport
	events   events.Bus
	stopSub  func()
	mu       sync.Mutex
	sessions map[string]*session
}

// New creates an Engine: it creates StateDir (0700) and loads or creates the
// device identity.
func New(cfg Config) (*Engine, error) {
	if cfg.StateDir == "" {
		return nil, errors.New("engine: StateDir is required")
	}
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return nil, err
	}
	load := identity.LoadOrCreate
	if cfg.FileKeyStore {
		load = identity.LoadOrCreateFile
	}
	l, err := load(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	if cfg.Chunking == (chunk.Params{}) {
		cfg.Chunking = chunk.Default
	}
	codec, err := chunkcodec.New(cfg.Chunking.Max)
	if err != nil {
		return nil, err
	}
	tr := cfg.Transport
	if tr == nil {
		tr = transport.Loopback{}
	}
	e := &Engine{cfg: cfg, id: l.Identity, warning: l.Warning, peers: peers.Open(cfg.StateDir),
		codec: codec, tr: tr, sessions: map[string]*session{}}
	ch, stop := e.events.Subscribe(4096)
	e.stopSub = stop
	go e.track(ch)
	return e, nil
}

// Close stops background work. Running sessions are cancelled and stay
// resumable.
func (e *Engine) Close() error {
	e.mu.Lock()
	for _, s := range e.sessions {
		if s.cancel != nil {
			s.cancel()
		}
	}
	e.mu.Unlock()
	e.stopSub()
	return nil
}

// StateDir returns the directory the Engine keeps its state in.
func (e *Engine) StateDir() string { return e.cfg.StateDir }

// Identity returns this device's identity.
func (e *Engine) Identity() identity.Identity { return e.id }

// IdentityWarning is non-empty when the device key could not go to the OS
// keychain; show it to the user once.
func (e *Engine) IdentityWarning() string { return e.warning }

// Peers is the paired-device store.
func (e *Engine) Peers() *peers.Store { return e.peers }

// Transport returns the transport in use.
func (e *Engine) Transport() transport.Transport { return e.tr }

// Events subscribes to session events. Call stop when done.
func (e *Engine) Events(buffer int) (<-chan events.Event, func()) { return e.events.Subscribe(buffer) }

// ctx helper for sessions run in the background.
func detach(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(context.WithoutCancel(ctx))
}
