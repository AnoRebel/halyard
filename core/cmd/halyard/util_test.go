package main

import (
	"errors"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/engine"
)

// A session that did not complete was already printed under --json; its
// error must only set the exit code, not print a second JSON object.
func TestSessionErrIsAlreadyReported(t *testing.T) {
	if err := sessionErr(engine.SessionInfo{State: engine.StateCompleted}); err != nil {
		t.Fatal(err)
	}
	for _, st := range []string{engine.StateFailed, engine.StatePaused, engine.StateDeclined} {
		err := sessionErr(engine.SessionInfo{ID: "s", State: st, Error: "x"})
		if err == nil || !errors.As(err, new(reportedError)) {
			t.Fatalf("%s: %v is not marked as reported", st, err)
		}
	}
}
