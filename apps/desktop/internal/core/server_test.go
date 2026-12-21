package core

import (
	"context"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
)

func TestServerAddresses(t *testing.T) {
	for raw, ok := range map[string]bool{
		"wss://h.example/v1/ws": true, "https://h.example": true, "ws://localhost:8080/v1/ws": true,
		"ws://h.example/v1/ws": false, "http://h.example": false, "h.example": false, "ftp://h.example": false,
	} {
		if err := checkServerURL(raw); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if got := linkServerURL("https://h.example:8443"); got != "wss://h.example:8443/v1/ws" {
		t.Error(got)
	}
	if got := linkServerURL("http://localhost:8080"); got != "ws://localhost:8080/v1/ws" {
		t.Error(got)
	}
	if !sameServer("wss://H.example/v1/ws", "https://h.example") || sameServer("wss://a.example/v1/ws", "https://b.example") {
		t.Error("sameServer")
	}
}

// The setting is saved even when the server can't be reached now, and says
// why; the engine stays without a server.
func TestSetServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	state := t.TempDir()
	s := NewService(state, engine.Config{FileKeyStore: true, PeerPort: freePort()})
	defer s.Core().Close()
	if _, err := s.SetServer(ctx, "http://h.example", ""); err == nil {
		t.Fatal("accepted plain http to another host")
	}
	v, err := s.SetServer(ctx, " ws://127.0.0.1:1/v1/ws ", " tok ")
	if err != nil {
		t.Fatal(err)
	}
	if v.URL != "ws://127.0.0.1:1/v1/ws" || v.Token != "tok" || v.Active != "" || v.Error == "" {
		t.Fatalf("%+v", v)
	}
	if got := loadServer(state); got.URL != v.URL || got.Token != "tok" {
		t.Fatalf("saved %+v", got)
	}
	if err := s.UseLinkServer(ctx, "http://127.0.0.1:1"); err == nil {
		t.Fatal("connected to nothing")
	}
	if _, err := s.JoinCode(ctx, "x-1234-5678", false); err == nil {
		t.Fatal("joined a code with no server")
	}
}
