package proto

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRoundTripEveryType(t *testing.T) {
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	msgs := []Message{
		Challenge{Nonce: []byte{1, 2, 3}, TokenRequired: true},
		Auth{Key: []byte("k"), Sig: []byte("s"), Token: "instance"},
		Welcome{DeviceID: "dev", STUN: "relay.example:3478"},
		Register{Endpoints: []string{"quic:203.0.113.5:47474"}},
		Lookup{DeviceID: "dev"},
		Peer{DeviceID: "dev", Key: []byte("k"), Online: true, Endpoints: []string{"quic:203.0.113.5:47474"}},
		TicketIssue{TTLSeconds: 600},
		Ticket{Ticket: "t-1", Expires: at},
		TicketRedeem{Ticket: "t-1"},
		Signal{To: "b", From: "a", Kind: SignalPunch, Data: json.RawMessage(`{"session":"s","addrs":["203.0.113.5:47474"],"at":"2026-12-20T10:00:00Z"}`)},
		RelayOpen{Session: "s", Peer: "b", Mode: "e2e"},
		RelayReady{Session: "s", URL: "wss://relay.example/v1/relay", Token: "r"},
		Error{Code: CodeForbidden, Message: "relay needs e2e"},
		DropCreate{Size: 1 << 20, Recipient: "b", TTLSeconds: 3600},
		DropCreated{ID: "d", URL: "https://relay.example/v1/drops/d", Token: "u", Expires: at},
		DropList{},
		Drops{Drops: []DropInfo{{ID: "d", URL: "https://relay.example/v1/drops/d", From: "a", Size: 1 << 20, Expires: at}}},
		DropDelete{ID: "d"},
		DropDeleted{ID: "d"},
	}
	seen := map[string]bool{}
	for _, m := range msgs {
		b, err := Encode(m, "req-1")
		if err != nil {
			t.Fatal(err)
		}
		env, got, err := Decode(b)
		if err != nil {
			t.Fatalf("%s: %v\n%s", Type(m), err, b)
		}
		if env.V != Version || env.Type != Type(m) || env.ID != "req-1" {
			t.Fatalf("%s: envelope %+v", Type(m), env)
		}
		if v := reflect.ValueOf(got).Elem().Interface(); !reflect.DeepEqual(v, m) {
			t.Fatalf("%s: got %+v, want %+v", Type(m), v, m)
		}
		seen[Type(m)] = true
	}
	for typ := range types {
		if !seen[typ] {
			t.Errorf("message type %q has no round-trip case", typ)
		}
	}
}

// The exact bytes other implementations must produce and accept.
func TestWireFormat(t *testing.T) {
	b, _ := Encode(Lookup{DeviceID: "abc"}, "7")
	if string(b) != `{"v":1,"type":"lookup","id":"7","device_id":"abc"}` {
		t.Fatalf("got %s", b)
	}
	b, _ = Encode(TicketIssue{}, "")
	if string(b) != `{"v":1,"type":"ticket_issue"}` {
		t.Fatalf("got %s", b)
	}
	b, _ = Encode(Challenge{Nonce: []byte{0xff, 0x00}}, "")
	if string(b) != `{"v":1,"type":"challenge","nonce":"/wA="}` {
		t.Fatalf("base64: got %s", b)
	}
	// Field order and unknown fields do not matter when decoding.
	_, m, err := Decode([]byte(`{"device_id":"abc","type":"lookup","future":true,"v":1}`))
	if err != nil || m.(*Lookup).DeviceID != "abc" {
		t.Fatal(m, err)
	}
}

func TestDecodeRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want error
	}{
		"other version": {`{"v":2,"type":"lookup","device_id":"abc"}`, ErrVersion},
		"no version":    {`{"type":"lookup"}`, ErrVersion},
		"unknown type":  {`{"v":1,"type":"teleport"}`, ErrUnknownType},
	} {
		if _, _, err := Decode([]byte(tc.in)); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	for name, in := range map[string]string{
		"not json":   `lookup abc`,
		"wrong type": `{"v":1,"type":"lookup","device_id":5}`,
		"oversize":   `{"v":1,"type":"lookup","device_id":"` + strings.Repeat("a", MaxMessage) + `"}`,
	} {
		if _, _, err := Decode([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
