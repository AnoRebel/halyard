package daemon

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// A paired device sends to a daemon that asks first; the client accepts.
func TestReceiveAndAnswer(t *testing.T) {
	u, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := u.LocalAddr().(*net.UDPAddr).Port
	u.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true, PeerPort: port})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	pln, _ := transport.Loopback{}.Listen(ctx, "")
	o, _ := b.PairOffer(time.Minute)
	go b.PairAccept(ctx, pln, o, "a")
	if _, err := a.PairJoin(ctx, pln.Addr().String(), o.Code, "b"); err != nil {
		t.Fatal(err)
	}

	ln, info, err := Listen(DefaultEndpoint(b.StateDir()), false)
	if err != nil {
		t.Fatal(err)
	}
	go Serve(ctx, b, ln, info)
	go Receive(ctx, b)
	var c *Client
	for c == nil {
		c, _ = Connect(ctx, b.StateDir())
		time.Sleep(20 * time.Millisecond)
	}
	dest := t.TempDir()
	if s, err := c.SetReceiveSettings(ctx, engine.ReceiveSettings{Dest: dest, AskPaired: true}); err != nil || s.Dest != dest || !s.AskPaired {
		t.Fatal(s, err)
	}

	src := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(src, []byte("hi"), 0o644)
	si, err := a.Send(ctx, engine.SendRequest{Paths: []string{src}, To: []engine.Target{{Peer: "b", Addr: fmt.Sprintf("lan:127.0.0.1:%d", port)}}})
	if err != nil {
		t.Fatal(err)
	}
	var rs []engine.Request
	for len(rs) == 0 {
		if rs, err = c.Requests(ctx); err != nil {
			t.Fatal(err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if rs[0].Session != si.ID || rs[0].Names[0] != "note.txt" {
		t.Fatalf("%+v", rs)
	}
	if err := c.Answer(ctx, si.ID, true); err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, si.ID); f.State != engine.StateCompleted {
		t.Fatalf("%+v", f)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "note.txt")); string(b) != "hi" {
		t.Fatalf("got %q", b)
	}
	if err := c.Answer(ctx, si.ID, true); err == nil {
		t.Fatal("answered twice")
	}
}

// A client that doesn't know a receive setting (here store) leaves it alone.
func TestReceiveSettingsKeepOmitted(t *testing.T) {
	e, _ := start(t)
	ctx := context.Background()
	c, err := Connect(ctx, e.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	s, _ := c.ReceiveSettings(ctx)
	s.Store = "s3"
	if s, err = c.SetReceiveSettings(ctx, s); err != nil || s.Store != "s3" {
		t.Fatal(s, err)
	}
	var got engine.ReceiveSettings
	if err := c.do(ctx, "PUT", "/v1/receive", map[string]any{"ask_paired": true}, &got); err != nil || got.Store != "s3" || !got.AskPaired {
		t.Fatalf("%+v %v", got, err)
	}
	s.Store = ""
	if s, err = c.SetReceiveSettings(ctx, s); err != nil || s.Store != "" {
		t.Fatal(s, err)
	}
}
