package main

import (
	"fmt"
	"net/url"
	"strings"

	"rsc.io/qr"
)

// qrQuiet is the blank border, in modules, that scanners need around a code.
const qrQuiet = 4

// qrText draws s as a QR code for a terminal, two module rows per text
// line. Light modules are drawn as blocks, as `qrencode -t UTF8` does, so
// the code reads right on the usual dark terminal background.
func qrText(s string) (string, error) {
	c, err := qr.Encode(s, qr.L)
	if err != nil {
		return "", err
	}
	light := func(x, y int) bool {
		return x < 0 || y < 0 || x >= c.Size || y >= c.Size || !c.Black(x, y)
	}
	var b strings.Builder
	for y := -qrQuiet; y < c.Size+qrQuiet; y += 2 {
		for x := -qrQuiet; x < c.Size+qrQuiet; x++ {
			top, bottom := light(x, y), light(x, y+1)
			if y+1 >= c.Size+qrQuiet {
				bottom = false // past the last row: the terminal background
			}
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// showQR prints link as a QR code on stderr when a person is watching:
// not with --json or --no-qr, and only to a terminal.
func showQR(a *app, link string) {
	if link == "" || a.jsonOut || a.noQR || !isTerminal(stderrFile(a)) {
		return
	}
	if s, err := qrText(link); err == nil {
		fmt.Fprint(a.stderr, s)
	}
}

// webCodeLink is the web app page on server where the other side uses code
// ("send" or "receive"), or "" when server has no web app address.
func webCodeLink(server, page, code string) string {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || page == "" {
		return ""
	}
	switch u.Scheme {
	case "wss", "https":
		u.Scheme = "https"
	case "ws", "http":
		u.Scheme = "http"
	default:
		return ""
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/" + page, Fragment: "c=" + code}).String()
}
