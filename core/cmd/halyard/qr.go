package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"rsc.io/qr"
)

// qrQuiet is the blank border, in modules, that scanners need around a code.
const qrQuiet = 4

// qrText draws s as a QR code for a terminal, two module rows per text
// line. With color, it sets black on white itself, so the code reads right
// on light and dark terminals alike. Without (NO_COLOR), light modules are
// drawn as blocks, as `qrencode -t UTF8` does, which suits the usual dark
// background.
func qrText(s string, color bool) (string, error) {
	c, err := qr.Encode(s, qr.L)
	if err != nil {
		return "", err
	}
	dark := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.Black(x, y)
	}
	var b strings.Builder
	for y := -qrQuiet; y < c.Size+qrQuiet; y += 2 {
		if color {
			b.WriteString("\x1b[30;107m")
		}
		for x := -qrQuiet; x < c.Size+qrQuiet; x++ {
			top, bottom := dark(x, y), dark(x, y+1)
			if !color {
				top, bottom = !top, !bottom // blocks are the light modules
				if y+1 >= c.Size+qrQuiet {
					bottom = false // past the last row: the terminal background
				}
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
		if color {
			b.WriteString("\x1b[0m")
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// showQR prints link as a QR code to w, where its text went, when a person
// is watching: not with --json or --no-qr, and only when w is a terminal.
func showQR(a *app, w io.Writer, link string) {
	f, _ := w.(*os.File)
	if link == "" || a.jsonOut || a.noQR || !isTerminal(f) {
		return
	}
	if s, err := qrText(link, os.Getenv("NO_COLOR") == ""); err == nil {
		fmt.Fprint(w, s)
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
	base := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), "/v1/ws"), "/") // a server under a sub-path keeps it
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: base + "/" + page, Fragment: "c=" + code}).String()
}
