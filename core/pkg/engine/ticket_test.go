package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/pairing"
)

// listenAll has b receive on every interface, as the app does, and returns
// its port; tests skip on machines with no network address for a ticket.
func listenAll(t *testing.T, ctx context.Context, b *Engine) int {
	t.Helper()
	ln, err := b.Listen(ctx, "lan:0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.UDPAddr).Port
	if len(localHints(port)) == 0 {
		t.Skip("no network interface to put in a ticket")
	}
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	return port
}

func TestTicketPairing(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	port := listenAll(t, ctx, b)
	evs, stop := b.Events(8)
	defer stop()
	it, err := b.IssueTicket(port, "laptop", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.PairTicket(ctx, it.Link, "desk")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != b.Identity().ID() || p.Name != "desk" || len(p.Addrs) != 1 {
		t.Fatalf("joiner saved %+v", p)
	}
	select {
	case got := <-it.Done:
		if got.ID != a.Identity().ID() || got.Name != "laptop" {
			t.Fatalf("issuer saved %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("issuer never saw the pairing")
	}
	if ev := <-evs; ev.Kind != events.Paired || ev.Peer != a.Identity().ID() {
		t.Fatalf("event %+v", ev)
	}

	// The saved address works for sending, with no discovery.
	src := filepath.Join(t.TempDir(), "f.txt")
	os.WriteFile(src, []byte("hi"), 0o644)
	i, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "desk"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Wait(ctx, i.ID); got.State != StateCompleted {
		t.Fatalf("send after ticket pairing: %+v", got)
	}

	// A ticket works once.
	c := newEngine(t)
	if _, err := c.PairTicket(ctx, it.Ticket, ""); err == nil {
		t.Fatal("a used ticket paired again")
	}
}

func TestTicketExpires(t *testing.T) {
	a, b := newEngine(t), newEngine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	port := listenAll(t, ctx, b)
	it, err := b.IssueTicket(port, "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := <-it.Done; ok {
		t.Fatal("Done delivered a device for an unused ticket")
	}
	time.Sleep(time.Second) // Expires has one-second resolution
	if _, err := a.PairTicket(ctx, it.Ticket, ""); !errors.Is(err, pairing.ErrExpired) {
		t.Fatalf("expired ticket: %v", err)
	}
	if b.hasTickets() {
		t.Fatal("expired ticket still held")
	}
}

func TestTicketLinkRoundTrip(t *testing.T) {
	b := newEngine(t)
	it, err := b.IssueTicket(47474, "", time.Minute)
	if err != nil {
		t.Skip(err)
	}
	fromLink, err1 := pairing.ParseTicket(it.Link)
	fromText, err2 := pairing.ParseTicket(it.Ticket)
	if err1 != nil || err2 != nil || fmt.Sprint(fromLink) != fmt.Sprint(fromText) {
		t.Fatalf("link %v / text %v differ", err1, err2)
	}
	if _, err := pairing.ParseTicket("halyard://pair?t=nope"); err == nil {
		t.Fatal("bad link parsed")
	}
}
