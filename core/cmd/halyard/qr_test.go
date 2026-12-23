package main

import (
	"bytes"
	"strings"
	"testing"

	"rsc.io/qr"
)

func TestQRText(t *testing.T) {
	const link = "https://halyard.example.com/send#c=17-4821-7703"
	c, _ := qr.Encode(link, qr.L)
	for _, color := range []bool{true, false} {
		s, err := qrText(link, color)
		if err != nil {
			t.Fatal(err)
		}
		if color != strings.Contains(s, "\x1b[30;107m") {
			t.Fatalf("color %v: escape codes %v", color, !color)
		}
		s = strings.NewReplacer("\x1b[30;107m", "", "\x1b[0m", "").Replace(s)
		lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		// Read the drawing back, module by module. With color a block is a
		// dark module (black on the white it sets); without, a light one.
		for y := 0; y < c.Size; y++ {
			row := []rune(lines[(y+qrQuiet)/2])
			for x := 0; x < c.Size; x++ {
				r := row[x+qrQuiet]
				top := (y+qrQuiet)%2 == 0
				block := r == '█' || (top && r == '▀') || (!top && r == '▄')
				if block != (c.Black(x, y) == color) {
					t.Fatalf("color %v: module %d,%d drawn %q, black=%v", color, x, y, r, c.Black(x, y))
				}
			}
		}
		if w := len([]rune(lines[0])); w != c.Size+2*qrQuiet {
			t.Fatalf("width %d", w)
		}
	}
}

func TestWebCodeLink(t *testing.T) {
	for _, tc := range []struct{ server, page, want string }{
		{"wss://h.example/v1/ws", "send", "https://h.example/send#c=1-2-3"},
		{"ws://127.0.0.1:8080/v1/ws", "receive", "http://127.0.0.1:8080/receive#c=1-2-3"},
		{"https://h.example", "send", "https://h.example/send#c=1-2-3"},
		{"", "send", ""},
		{"wss://h.example/v1/ws", "", ""},
		{"wss://h.example/halyard/v1/ws", "send", "https://h.example/halyard/send#c=1-2-3"},
		{"https://h.example/halyard/", "send", "https://h.example/halyard/send#c=1-2-3"},
		{"wss://h.example/v1/ws/", "send", "https://h.example/send#c=1-2-3"},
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
		showQR(a, a.stderr, "https://h.example/send#c=1")
	}
	if buf.Len() != 0 {
		t.Fatalf("printed %q", buf.String())
	}
}
