// Package advisory tells a server's admin about newer Halyard releases. It
// reads the same release manifest as the apps and only reports: operators
// update the binary or image themselves.
package advisory

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

// Advisory is the result of the last check.
type Advisory struct {
	Current   string    `json:"current"`
	Available string    `json:"available,omitempty"` // a newer release, if any
	Critical  bool      `json:"critical"`            // the release marks itself critical
	Notes     string    `json:"notes,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
	Problem   string    `json:"problem,omitempty"` // why the last check failed
}

// Checker checks one manifest URL.
type Checker struct {
	url     string
	current string
	client  *http.Client
	log     *slog.Logger

	mu   sync.Mutex
	last Advisory
}

// New returns a checker for manifestURL, reporting against version current.
func New(manifestURL, current string, log *slog.Logger) *Checker {
	return &Checker{url: manifestURL, current: current, client: &http.Client{Timeout: time.Minute}, log: log,
		last: Advisory{Current: current}}
}

// Last returns the latest result.
func (c *Checker) Last() Advisory {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Check reads the manifest now and logs a newer release: as a warning when
// it's critical. The manifest's version and flags are not signed (only
// artifacts are), so an advisory is information, never an action.
func (c *Checker) Check(ctx context.Context) Advisory {
	a := Advisory{Current: c.current, CheckedAt: time.Now().UTC()}
	m, err := update.Fetch(ctx, c.client, c.url)
	if err != nil {
		a.Problem = err.Error()
		c.log.Info("release check failed", "err", err)
	} else if update.Newer(m.Version, c.current) {
		a.Available, a.Notes = m.Version, m.Notes
		a.Critical, _ = m.Metadata["critical"].(bool)
		if a.Critical {
			c.log.Warn("a critical Halyard release is available; update this server", "current", c.current, "available", m.Version)
		} else {
			c.log.Info("a newer Halyard release is available", "current", c.current, "available", m.Version)
		}
	}
	c.mu.Lock()
	c.last = a
	c.mu.Unlock()
	return a
}

// Run checks shortly after start and then every interval until ctx ends.
func (c *Checker) Run(ctx context.Context, first, every time.Duration) {
	t := time.NewTimer(first)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.Check(ctx)
			t.Reset(every)
		}
	}
}
