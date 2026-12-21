package hub

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/server/internal/config"
)

// A daemon receives a link drop into its receive folder in the background,
// reporting progress, and needs no server of its own for it.
func TestDaemonReceiveDrop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cfg := config.Defaults(config.SelfHost)
	cfg.STUNListen = ""
	e := start(t, cfg)
	a, b := newEngine(t), newEngine(t)
	if err := a.UseRendezvous(ctx, e.url, ""); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("drop for the desktop ", 40_000)
	src := filepath.Join(t.TempDir(), "plan.txt")
	os.WriteFile(src, []byte(body), 0o600)
	drop, err := a.SendDrop(ctx, engine.DropRequest{Paths: []string{src}})
	if err != nil || drop.Link == "" {
		t.Fatal(drop, err)
	}

	ln, info, err := daemon.Listen(daemon.DefaultEndpoint(b.StateDir()), false)
	if err != nil {
		t.Fatal(err)
	}
	go daemon.Serve(ctx, b, ln, info)
	var c *daemon.Client
	for c == nil {
		c, _ = daemon.Connect(ctx, b.StateDir())
		time.Sleep(20 * time.Millisecond)
	}
	dest := t.TempDir()
	if _, err := c.SetReceiveSettings(ctx, engine.ReceiveSettings{Dest: dest}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReceiveDrop(ctx, "https://example.org/not-a-drop", false); err == nil {
		t.Fatal("accepted a link that isn't a drop")
	}
	d, err := c.ReceiveDrop(ctx, drop.Link, false)
	if err != nil || d.Dest != dest {
		t.Fatal(d, err)
	}
	for !d.Done && ctx.Err() == nil {
		time.Sleep(50 * time.Millisecond)
		d, _ = c.DropReceive(ctx, d.ID)
	}
	if d.Error != "" || d.From != a.Identity().ID() || len(d.Paths) != 1 || d.Total <= 0 || d.Got != d.Total {
		t.Fatalf("%+v", d)
	}
	if got, _ := os.ReadFile(filepath.Join(dest, d.Paths[0])); string(got) != body {
		t.Fatal("received file differs")
	}
	if _, err := c.DropReceive(ctx, "nope"); err == nil {
		t.Fatal("found a receive that doesn't exist")
	}
	if err := c.CancelDropReceive(ctx, d.ID); err == nil {
		t.Fatal("cancelled a receive that had finished")
	}

	// Cancelling one that is still running stops it and says so.
	big := filepath.Join(t.TempDir(), "big.bin")
	os.WriteFile(big, make([]byte, 64<<20), 0o600)
	drop2, err := a.SendDrop(ctx, engine.DropRequest{Paths: []string{big}})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := c.ReceiveDrop(ctx, drop2.Link, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CancelDropReceive(ctx, d2.ID); err != nil {
		t.Fatal(err)
	}
	for !d2.Done && ctx.Err() == nil {
		time.Sleep(50 * time.Millisecond)
		d2, _ = c.DropReceive(ctx, d2.ID)
	}
	if !d2.Canceled || d2.Error != "" || len(d2.Paths) != 0 {
		t.Fatalf("%+v", d2)
	}
}
