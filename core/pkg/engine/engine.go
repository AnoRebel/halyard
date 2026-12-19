// Package engine is the embeddable Halyard transfer engine. The CLI, the
// desktop app, and future mobile apps each create their own Engine; there is
// no package-level state.
package engine

import (
	"errors"
	"os"
)

// Config configures an Engine.
type Config struct {
	// StateDir holds identity fallback files and session journals. Required.
	StateDir string
}

// Engine is one running instance of the transfer engine.
type Engine struct {
	cfg Config
}

// New creates an Engine, creating StateDir (0700) if it does not exist.
func New(cfg Config) (*Engine, error) {
	if cfg.StateDir == "" {
		return nil, errors.New("engine: StateDir is required")
	}
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return nil, err
	}
	return &Engine{cfg: cfg}, nil
}

// StateDir returns the directory the Engine keeps its state in.
func (e *Engine) StateDir() string { return e.cfg.StateDir }
