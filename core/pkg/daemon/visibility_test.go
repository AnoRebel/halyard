package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
)

func TestVisibilityAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	e, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	ln, info, err := Listen(DefaultEndpoint(e.StateDir()), false)
	if err != nil {
		t.Fatal(err)
	}
	go Serve(ctx, e, ln, info)
	var c *Client
	for c == nil {
		c, _ = Connect(ctx, e.StateDir())
		time.Sleep(20 * time.Millisecond)
	}
	if v, err := c.Visibility(ctx); err != nil || v.Hidden || !v.Visible {
		t.Fatalf("default: %+v %v", v, err)
	}
	s, _ := c.ReceiveSettings(ctx)
	s.Hidden = true
	if _, err := c.SetReceiveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if v, _ := c.Visibility(ctx); !v.Hidden || v.Visible {
		t.Fatalf("hidden: %+v", v)
	}
	if v, err := c.ShowFor(ctx, 10*time.Minute); err != nil || !v.Visible || time.Until(v.Until) < 9*time.Minute {
		t.Fatalf("shown: %+v %v", v, err)
	}
	if v, _ := c.ShowFor(ctx, 0); v.Visible {
		t.Fatalf("hidden again: %+v", v)
	}
	if _, err := c.ShowFor(ctx, 48*time.Hour); err == nil {
		t.Fatal("accepted two days")
	}
}
