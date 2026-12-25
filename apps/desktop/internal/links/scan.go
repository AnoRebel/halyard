package links

import (
	"errors"
	"net/url"
	"path"
	"strings"
)

// Why scanned text can't be used, for the window to put in words.
const (
	Foreign  = "foreign"  // not one of Halyard's QR codes
	Sending  = "sending"  // a code of a device that waits to receive
	Damaged  = "damaged"  // Halyard's, but incomplete or wrong
	Insecure = "insecure" // through a server without https
)

// Scanned is what a QR code stands for, or why it can't be used.
type Scanned struct {
	Link    *Link  `json:"link,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// Scan reads the text of a QR code. Halyard shows halyard:// links, drop
// links, and links to the web app that carry a one-time code (#c=CODE). All
// go through Parse, so a QR code can do no more than a link.
func (s *Service) Scan(text string) Scanned {
	raw := strings.TrimSpace(text)
	u, err := url.Parse(raw)
	if err != nil {
		return Scanned{Problem: Foreign}
	}
	switch strings.ToLower(u.Scheme) {
	case "halyard":
	case "https", "http":
		frag, _ := url.ParseQuery(u.Fragment)
		code, page := frag.Get("c"), path.Base(u.Path)
		switch {
		case strings.HasPrefix(u.Path, "/d/") && u.Fragment != "":
			raw = "halyard://drop?u=" + url.QueryEscape(raw)
		case page == "receive" && code != "":
			raw = "halyard://receive?" + url.Values{"c": {code}, "s": {u.Scheme + "://" + u.Host}}.Encode()
		case page == "send" && code != "":
			return Scanned{Problem: Sending}
		default:
			return Scanned{Problem: Foreign}
		}
	default:
		return Scanned{Problem: Foreign}
	}
	l, err := Parse(raw)
	if errors.Is(err, errInsecure) {
		return Scanned{Problem: Insecure}
	}
	if err != nil {
		return Scanned{Problem: Damaged}
	}
	return Scanned{Link: &l}
}
