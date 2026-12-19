package transport

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
	"time"
)

func TestLoopbackOnly(t *testing.T) {
	var l Loopback
	ctx := context.Background()
	for _, a := range []string{"0.0.0.0:0", "192.168.1.5:9", "[::]:0"} {
		if _, err := l.Listen(ctx, a); err == nil {
			t.Fatalf("listened on %s", a)
		}
		if _, err := l.Dial(ctx, a); err == nil {
			t.Fatalf("dialed %s", a)
		}
	}
	ln, err := l.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { c, _ := ln.Accept(); c.Close() }()
	c, err := l.Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// fake dials succeed only for addresses in ok, optionally after a delay.
type fake struct {
	name  string
	relay bool
	ok    map[string]bool
	delay time.Duration
	dials *[]string
}

func (f fake) Name() string { return f.name }
func (f fake) Relay() bool  { return f.relay }
func (f fake) Listen(context.Context, string) (net.Listener, error) {
	return nil, errors.New("not used")
}
func (f fake) Dial(ctx context.Context, addr string) (net.Conn, error) {
	*f.dials = append(*f.dials, f.name+":"+addr)
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if !f.ok[addr] {
		return nil, errors.New("unreachable")
	}
	a, b := net.Pipe()
	b.Close()
	return a, nil
}

func TestRegistryDialOrder(t *testing.T) {
	var dials []string
	var r Registry
	r.Add(fake{name: "lan", ok: map[string]bool{}, dials: &dials}, 0)
	r.Add(fake{name: "slow", ok: map[string]bool{"s": true}, delay: time.Second, dials: &dials}, 20*time.Millisecond)
	r.Add(fake{name: "relay", relay: true, ok: map[string]bool{"r": true}, dials: &dials}, 0)

	// Endpoints given in reverse; the registry's preference order wins.
	eps := []Endpoint{{"relay", "r"}, {"slow", "s"}, {"lan", "a"}, {"lan", "b"}, {"gone", "x"}}
	c, tr, attempts, err := r.Dial(context.Background(), eps, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if tr.Name() != "relay" {
		t.Fatalf("used %s", tr.Name())
	}
	if want := []string{"lan:a", "lan:b", "slow:s", "relay:r"}; !slices.Equal(dials, want) {
		t.Fatalf("dial order %v, want %v", dials, want)
	}
	if len(attempts) != 5 || attempts[0].Error != "unknown transport" || attempts[3].Error == "" || attempts[4].Error != "" {
		t.Fatalf("attempts %+v", attempts)
	}

	// A policy can rule out the relay: then nothing is reachable.
	dials = nil
	noRelay := func(t Transport) error {
		if t.Relay() {
			return errors.New("relay needs e2e")
		}
		return nil
	}
	_, _, attempts, err = r.Dial(context.Background(), eps, noRelay)
	if !errors.Is(err, ErrNoPath) || slices.Contains(dials, "relay:r") || attempts[len(attempts)-1].Error != "relay needs e2e" {
		t.Fatalf("err %v dials %v attempts %+v", err, dials, attempts)
	}
}

func TestParseEndpoint(t *testing.T) {
	known := func(n string) bool { return n == "lan" || n == "loopback" }
	for in, want := range map[string]Endpoint{
		"lan:192.168.1.4:47474": {"lan", "192.168.1.4:47474"},
		"127.0.0.1:47474":       {"loopback", "127.0.0.1:47474"},
		"[::1]:47474":           {"loopback", "[::1]:47474"},
	} {
		if got := ParseEndpoint(in, "loopback", known); got != want {
			t.Errorf("%s: got %+v", in, got)
		}
	}
}
