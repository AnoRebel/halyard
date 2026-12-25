package links

import (
	"encoding/base64"
	"net/url"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/pairing"
)

func TestScan(t *testing.T) {
	offer, err := pairing.NewTicket(identity.FromSeed(make([]byte, 32)), []string{"lan:192.0.2.1:47474"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ticket := offer.Ticket.Encode()
	drop := "https://h.example/d/abc123#" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for text, want := range map[string]Link{
		"halyard://pair?t=" + url.QueryEscape(ticket): {Kind: Pair, Ticket: ticket},
		" https://h.example/receive#c=17-4821-7703\n": {Kind: Receive, Code: "17-4821-7703", Server: "https://h.example"},
		drop: {Kind: Drop, Drop: drop},
	} {
		if got := new(Service).Scan(text); got.Link == nil || *got.Link != want {
			t.Errorf("%s: got %+v, want %+v", text, got, want)
		}
	}
	for text, want := range map[string]string{
		"":                                     Foreign,
		"hello":                                Foreign,
		"17-4821-7703":                         Foreign, // without its server it leads nowhere
		"https://example.com/":                 Foreign,
		"https://example.com/receive":          Foreign,
		"javascript:alert(1)":                  Foreign,
		"WIFI:S:home;T:WPA;P:secret;;":         Foreign,
		"https://h.example/send#c=1-2345-6789": Sending,
		"https://h.example/receive#c=1":        Damaged,
		"http://h.example/receive#c=17-4821-7703": Damaged, // no https
		"https://h.example/d/abc123#short":        Damaged,
		"halyard://pair?t=halyard1:nope":          Damaged,
		"halyard://format-disk":                   Damaged,
	} {
		if got := new(Service).Scan(text); got.Link != nil || got.Problem != want {
			t.Errorf("%q: got %+v, want %s", text, got, want)
		}
	}
}
