package discovery

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// DefaultPort is where Halyard listens on overlay addresses (the probe
// confirms it).
const DefaultPort = 47474

// ErrUnavailable means a discovery source is not installed, not running, or
// not connected. Other sources keep working.
var ErrUnavailable = errors.New("discovery source unavailable")

// Runner runs a command and returns its standard output. Overlay adapters
// read their client's status through it; tests replace it with recorded
// output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec runs real commands.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s is not installed", ErrUnavailable, name)
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return nil, fmt.Errorf("%w: %s failed: %s", ErrUnavailable, name, firstLine(ee.Stderr))
	}
	return out, err
}

func firstLine(b []byte) string {
	for i, c := range b {
		if c == '\n' {
			return string(b[:i])
		}
	}
	return string(b)
}
