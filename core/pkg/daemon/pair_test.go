package daemon

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
)

// The daemon issues a ticket another device uses, and uses another device's
// ticket.
func TestPairWithTickets(t *testing.T) {
	u, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	port := u.LocalAddr().(*net.UDPAddr).Port
	u.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	newEngine := func(port int) *engine.Engine {
		e, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true, PeerPort: port})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close() })
		return e
	}
	b := newEngine(port)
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

	it, err := c.IssueTicket(ctx, "phone", 5*time.Minute)
	if err != nil {
		t.Skip(err) // no network address on this machine
	}
	a := newEngine(0)
	if _, err := a.PairTicket(ctx, it.Link, "desk"); err != nil {
		t.Fatal(err)
	}
	if p, err := b.Paired().Find("phone"); err != nil || p.ID != a.Identity().ID() {
		t.Fatalf("daemon saved %+v, %v", p, err)
	}

	x := newEngine(0)
	xl, err := x.Listen(ctx, "lan:0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	go x.Receive(ctx, xl, engine.ReceiveOptions{Dest: t.TempDir()})
	xt, err := x.IssueTicket(xl.Addr().(*net.UDPAddr).Port, "", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.PairTicket(ctx, xt.Ticket, "tablet")
	if err != nil || p.ID != x.Identity().ID() || p.Name != "tablet" {
		t.Fatalf("pair through the daemon: %+v, %v", p, err)
	}
	if _, err := c.PairTicket(ctx, "halyard1:nope", ""); err == nil {
		t.Fatal("a bad ticket paired")
	}
}
