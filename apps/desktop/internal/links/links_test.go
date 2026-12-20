package links

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/pairing"
)

func TestParse(t *testing.T) {
	id := identity.FromSeed(make([]byte, 32))
	offer, err := pairing.NewTicket(id, []string{"lan:192.0.2.1:47474"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ticket := offer.Ticket.Encode()
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	drop := "https://h.example/d/abc123#" + key

	ok := map[string]Link{
		"halyard://pair?t=" + url.QueryEscape(ticket):            {Kind: Pair, Ticket: ticket},
		"halyard://receive?c=17-4821-7703&s=https://h.example":   {Kind: Receive, Code: "17-4821-7703", Server: "https://h.example"},
		"halyard://receive?c=1748217703&s=http://127.0.0.1:8080": {Kind: Receive, Code: "1748217703", Server: "http://127.0.0.1:8080"},
		"halyard://drop?u=" + url.QueryEscape(drop):              {Kind: Drop, Drop: drop},
		"halyard://drop?u=https://h.example/d/abc123#" + key:     {Kind: Drop, Drop: drop}, // # not encoded
		"HALYARD://Receive?c=17-4821-7703&s=https://h.example":   {Kind: Receive, Code: "17-4821-7703", Server: "https://h.example"},
	}
	for raw, want := range ok {
		got, err := Parse(raw)
		if err != nil || got != want {
			t.Errorf("%s:\n got %+v, %v\nwant %+v", raw, got, err, want)
		}
	}

	bad := map[string]string{
		"https://h.example/d/abc":                                                  "not a halyard",
		"halyard://wipe?all=1":                                                     "not supported",
		"halyard://pair?t=halyard1:garbage":                                        "pairing link",
		"halyard://receive?c=12&s=https://h.example":                               "not a code",
		"halyard://receive?c=17-4821-7703":                                         "server",
		"halyard://receive?c=17-4821-7703&s=http://evil.example":                   "https",
		"halyard://receive?c=17-4821-7703&s=javascript:alert(1)":                   "server",
		"halyard://drop?u=https://h.example/d/abc123":                              "key",
		"halyard://drop?u=" + url.QueryEscape("http://evil.example/d/abc123#"+key): "https",
	}
	for raw, want := range bad {
		if _, err := Parse(raw); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want error containing %q, got %v", raw, want, err)
		}
	}
}

func TestFind(t *testing.T) {
	if l, ok := Find([]string{"/usr/bin/halyard-desktop", "--x", "halyard://pair?t=x"}); !ok || l != "halyard://pair?t=x" {
		t.Fatal(l, ok)
	}
	if _, ok := Find([]string{"halyard-desktop"}); ok {
		t.Fatal("found a link in plain args")
	}
}

func TestServicePendingOnce(t *testing.T) {
	var s Service
	if s.Pending() != nil {
		t.Fatal("pending before any link")
	}
	s.Open("halyard://wipe")
	o := s.Pending()
	if o == nil || o.Link != nil || !strings.Contains(o.Error, "not supported") {
		t.Fatalf("%+v", o)
	}
	if s.Pending() != nil {
		t.Fatal("a link was handed out twice")
	}
}
