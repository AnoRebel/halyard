package wire

import (
	"bytes"
	"net"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	a, b := net.Pipe()
	ca, cb := New(a), New(b)
	go func() {
		ca.Send("hello", map[string]int{"v": 1})
		ca.SendChunk(Chunk{Index: 7, Flags: 1, Payload: []byte("data")})
	}()
	f, err := cb.Recv()
	if err != nil || f.Kind != "hello" {
		t.Fatalf("%v %+v", err, f)
	}
	var m map[string]int
	if f.Decode(&m); m["v"] != 1 {
		t.Fatal("bad body")
	}
	f, err = cb.Recv()
	if err != nil || f.Chunk == nil || f.Chunk.Index != 7 || f.Chunk.Flags != 1 || !bytes.Equal(f.Chunk.Payload, []byte("data")) {
		t.Fatalf("%v %+v", err, f)
	}
}

func TestRejectsOversizedAndGarbage(t *testing.T) {
	a, b := net.Pipe()
	go a.Write([]byte{0, 0xff, 0xff, 0xff, 0xff})
	if _, err := New(b).Recv(); err != ErrFrameTooLarge {
		t.Fatalf("got %v", err)
	}
	a, b = net.Pipe()
	go a.Write([]byte{9, 0, 0, 0, 0})
	if _, err := New(b).Recv(); err == nil {
		t.Fatal("unknown type accepted")
	}
}
