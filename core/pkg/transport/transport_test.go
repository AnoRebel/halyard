package transport

import (
	"context"
	"testing"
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
