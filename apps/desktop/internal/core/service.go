package core

import (
	"context"
	"errors"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
)

// Service is what the window may call. It is created before the engine
// starts, so a failure to start (another Halyard holding the state, say)
// shows in the window instead of keeping it from opening.
type Service struct {
	core *Core
	err  error
}

// NewService starts the core for stateDir.
func NewService(stateDir string, cfg engine.Config) *Service {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := Start(ctx, stateDir, cfg)
	return &Service{core: c, err: err}
}

// Status says how the app reaches its engine.
type Status struct {
	Mode     string `json:"mode"` // attached | in-process | "" when not started
	StateDir string `json:"stateDir"`
	Error    string `json:"error,omitempty"`
}

// Status reports the mode, or why the engine did not start.
func (s *Service) Status() Status {
	if s.err != nil {
		return Status{Error: s.err.Error()}
	}
	return Status{Mode: s.core.Mode, StateDir: s.core.StateDir}
}

var errNotStarted = errors.New("the transfer engine did not start")

func (s *Service) ready() error {
	if s.core == nil {
		return errNotStarted
	}
	return nil
}

// Sessions lists sessions (running, paused, and resumable).
func (s *Service) Sessions(ctx context.Context) ([]engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Sessions(ctx)
}

// Pause pauses a session.
func (s *Service) Pause(ctx context.Context, id string) (engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return engine.SessionInfo{}, err
	}
	return s.core.Pause(ctx, id)
}

// Resume resumes a session.
func (s *Service) Resume(ctx context.Context, id string) (engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return engine.SessionInfo{}, err
	}
	return s.core.Resume(ctx, id)
}

// Core is the running core, or nil if it didn't start.
func (s *Service) Core() *Core { return s.core }

// Close stops an in-process engine; called when the app quits.
func (s *Service) Close() {
	if s.core != nil {
		s.core.Close()
	}
}
