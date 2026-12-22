package main

import (
	"bytes"
	"strings"
	"testing"

	"rsc.io/qr"
)

func TestQRText(t *testing.T) {
	const link = "https://halyard.example.com/send#c=17-4821-7703"
	s, err := qrText(link)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := qr.Encode(link, qr.L)
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	// Read the drawing back, module by module: a dark module is a missing
	// half block.
	for y := 0; y < c.Size; y++ {
		row := []rune(lines[(y+qrQuiet)/2])
		for x := 0; x < c.Size; x++ {
			r := row[x+qrQuiet]
			top := (y+qrQuiet)%2 == 0
			light := r == '█' || (top && r == '▀') || (!top && r == '▄')
			if light == c.Black(x, y) {
				t.Fatalf("module %d,%d drawn %q, black=%v", x, y, r, c.Black(x, y))
			}
		}
	}
	if w := len([]rune(lines[0])); w != c.Size+2*qrQuiet {
		t.Fatalf("width %d", w)
	}
}

func TestWebCodeLink(t *testing.T) {
	for _, tc := range []struct{ server, page, want string }{
		{"wss://h.example/v1/ws", "send", "https://h.example/send#c=1-2-3"},
		{"ws://127.0.0.1:8080/v1/ws", "receive", "http://127.0.0.1:8080/receive#c=1-2-3"},
		{"https://h.example", "send", "https://h.example/send#c=1-2-3"},
		{"", "send", ""},
		{"wss://h.example/v1/ws", "", ""},
	} {
		if got := webCodeLink(tc.server, tc.page, "1-2-3"); got != tc.want {
			t.Errorf("%s %s: %q, want %q", tc.server, tc.page, got, tc.want)
		}
	}
}

// No QR code for scripts: not with --json, --no-qr, or off a terminal.
func TestShowQRQuiet(t *testing.T) {
	var buf bytes.Buffer
	for _, a := range []*app{{stderr: &buf}, {stderr: &buf, jsonOut: true}, {stderr: &buf, noQR: true}} {
		showQR(a, "https://h.example/send#c=1")
	}
	if buf.Len() != 0 {
		t.Fatalf("printed %q", buf.String())
	}
}
