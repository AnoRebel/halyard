package engine

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

func TestMeasure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a, b := newEngine(t), newEngine(t)
	pair(t, a, b)
	for _, addr := range []string{"", "lan:127.0.0.1:0"} {
		ln, err := b.Listen(ctx, addr)
		if err != nil {
			t.Fatal(err)
		}
		go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
		at := ln.Addr().String()
		if addr != "" {
			at = "lan:" + at
		}
		m, err := a.MeasureAddr(ctx, "b", at, true)
		if err != nil {
			t.Fatalf("%s: %v", at, err)
		}
		if m.Path != ln.Transport.Name() || m.LatencyMs <= 0 || m.SpreadMs < 0 || m.Bytes <= 0 || m.Bytes > BurstMaxBytes+burstFrame || m.BytesPerS <= 0 {
			t.Fatalf("%s: %+v", at, m)
		}
		// Latency only: no burst, and so no rate limit.
		if l, err := a.MeasureAddr(ctx, "b", at, false); err != nil || l.LatencyMs <= 0 || l.Bytes != 0 {
			t.Fatalf("%s latency: %+v %v", at, l, err)
		}
		// A second burst on the same connection within 30 s is refused.
		_, err = a.MeasureAddr(ctx, "b", at, true)
		var r *RefusedError
		if !errors.As(err, &r) || r.Reason != "rate_limited" || r.RetryAfter <= 0 || r.RetryAfter > burstInterval {
			t.Fatalf("%s second burst: %v", at, err)
		}
	}

	// A device b isn't paired with knows b's key, but b refuses it.
	c := newEngine(t)
	c.peers.Trust(peers.Peer{ID: b.Identity().ID(), Name: "b", Key: b.Identity().Public()})
	ln, _ := b.Listen(ctx, "")
	go b.Receive(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	_, err := c.MeasureAddr(ctx, "b", ln.Addr().String(), true)
	var r *RefusedError
	if !errors.As(err, &r) || r.Reason != "not_paired" {
		t.Fatalf("stranger: %v", err)
	}
}

// The responder's caps, without a handshake (answerMeasure starts after it).
func TestMeasureCaps(t *testing.T) {
	e := newEngine(t)
	client, server := net.Pipe()
	defer client.Close()
	go func() { e.answerMeasure(server, "p", true, "loopback"); server.Close() }()
	w := wire.New(client)
	for i := range maxPings {
		if w.Send("ping", mPing{Seq: i}) != nil {
			t.Fatal("send")
		}
		if f, err := w.Recv(); err != nil || f.Kind != "pong" {
			t.Fatalf("ping %d: %v %v", i, f, err)
		}
	}
	go w.Send("ping", mPing{Seq: maxPings})
	if _, err := w.Recv(); err == nil {
		t.Fatal("answered more than maxPings pings")
	}

	// A burst past its byte cap is cut off.
	c2, s2 := net.Pipe()
	defer c2.Close()
	errc := make(chan error, 1)
	go func() { _, err := receiveBurst(wire.New(s2), 1<<20, time.Second); errc <- err; s2.Close() }()
	w2 := wire.New(c2)
	data := make([]byte, burstFrame)
	for i := 0; i < 16; i++ {
		if w2.SendChunk(wire.Chunk{Index: uint64(i), Payload: data}) != nil {
			break // the responder stopped reading
		}
	}
	if err := <-errc; err == nil {
		t.Fatal("a burst over its cap was accepted")
	}
}
