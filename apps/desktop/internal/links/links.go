// Package links reads halyard:// links. A link only names a flow for the
// window to show; nothing is accepted or sent until the user confirms there.
//
//	halyard://pair?t=halyard1:…              pair with a device (ticket)
//	halyard://receive?c=CODE&s=https://SERVER receive with a one-shot code
//	halyard://drop?u=https://SERVER/d/ID#KEY  open a drop
package links

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/pairing"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
)

// Kinds of links.
const (
	Pair    = "pair"
	Receive = "receive"
	Drop    = "drop"
)

// Link is a parsed halyard:// link, as the window receives it.
type Link struct {
	Kind   string `json:"kind"`
	Ticket string `json:"ticket,omitempty"` // pair
	Code   string `json:"code,omitempty"`   // receive
	Server string `json:"server,omitempty"` // receive
	Drop   string `json:"drop,omitempty"`   // drop: the https drop link
}

// Find returns the first halyard:// argument, if any (how a link arrives on
// Linux and Windows: as the program's argument).
func Find(args []string) (string, bool) {
	for _, a := range args {
		if strings.HasPrefix(strings.ToLower(a), "halyard:") {
			return a, true
		}
	}
	return "", false
}

// Parse checks a link fully; an error says what is wrong with it.
func Parse(raw string) (Link, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "halyard") {
		return Link{}, errors.New("not a halyard:// link")
	}
	kind := u.Host // halyard://pair?… parses "pair" as the host
	if kind == "" {
		kind = strings.Trim(u.Opaque+u.Path, "/") // halyard:pair?…
	}
	q := u.Query()
	switch strings.ToLower(kind) {
	case Pair:
		t := q.Get("t")
		if _, err := pairing.ParseTicket(t); err != nil {
			return Link{}, fmt.Errorf("pairing link: %w", err)
		}
		return Link{Kind: Pair, Ticket: t}, nil
	case Receive:
		c := q.Get("c")
		if _, _, err := engine.ParseCode(c); err != nil {
			return Link{}, fmt.Errorf("receive link: %w", err)
		}
		s := q.Get("s")
		if err := checkServer(s); err != nil {
			return Link{}, fmt.Errorf("receive link: %w", err)
		}
		return Link{Kind: Receive, Code: c, Server: s}, nil
	case Drop:
		d := q.Get("u")
		if !strings.Contains(d, "#") && u.Fragment != "" {
			d += "#" + u.Fragment // the drop key's # was not percent-encoded
		}
		if _, _, err := rendezvous.ParseDropLink(d); err != nil {
			return Link{}, fmt.Errorf("drop link: %w", err)
		}
		if err := checkServer(d); err != nil {
			return Link{}, fmt.Errorf("drop link: %w", err)
		}
		return Link{Kind: Drop, Drop: d}, nil
	}
	return Link{}, fmt.Errorf("halyard://%s links are not supported (pair, receive, and drop are)", kind)
}

var errInsecure = errors.New("must use https")

// checkServer allows https, and plain http only to this machine.
func checkServer(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return errors.New("missing or malformed server address")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if ip := net.ParseIP(u.Hostname()); u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
	}
	return fmt.Errorf("server %s: %w", u.Host, errInsecure)
}
