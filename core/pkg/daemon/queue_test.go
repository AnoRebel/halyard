package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
)

func TestQueueThroughAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e, _ := start(t)
	c, err := Connect(ctx, e.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	l, err := c.TransferLimits(ctx)
	if err != nil || l != (engine.TransferLimits{Sends: 3, Receives: 3}) {
		t.Fatalf("defaults: %+v %v", l, err)
	}
	if l, err = c.SetTransferLimits(ctx, engine.TransferLimits{Sends: 1, Receives: 2}); err != nil || l.Sends != 1 || e.TransferLimits().Receives != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := c.SetTransferLimits(ctx, engine.TransferLimits{Sends: -1}); err == nil {
		t.Fatal("took a negative limit")
	}
	pairWith(t, e, "p")
	// Nobody answers there: the send fails and is kept, with its priority.
	src := filepath.Join(t.TempDir(), "report.pdf")
	os.WriteFile(src, []byte("x"), 0o600)
	i, err := c.Send(ctx, engine.SendRequest{Paths: []string{src}, Priority: "low", To: []engine.Target{{Peer: "p", Addr: "127.0.0.1:1"}}})
	if err != nil || i.Priority != "low" || len(i.Names) != 1 || i.Names[0] != "report.pdf" || i.Files != 1 {
		t.Fatalf("%+v %v", i, err)
	}
	if i, err = c.SetPriority(ctx, i.ID, "high", false); err != nil || i.Priority != "high" {
		t.Fatalf("%+v %v", i, err)
	}
	if _, err := c.SetPriority(ctx, i.ID, "urgent", false); err == nil {
		t.Fatal("took an unknown priority")
	}
	if _, err := c.SetPriority(ctx, "nope", "high", false); err == nil {
		t.Fatal("changed a session that doesn't exist")
	}
	c.Wait(ctx, i.ID)
	if c.Forget(ctx, i.ID) == nil {
		t.Fatal("forgot a failed session, which can still be resumed")
	}
	if err := c.Forget(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if ss, _ := c.Sessions(ctx); len(ss) != 1 {
		t.Fatalf("clearing removed an unfinished session: %+v", ss)
	}
}
