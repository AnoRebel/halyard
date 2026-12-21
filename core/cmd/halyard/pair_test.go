package main

import (
	"fmt"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"
)

var ticketRE = regexp.MustCompile(`(?m)^(halyard1:\S+)$`)

// Two devices pair with a ticket: one shows it, the other uses it.
func TestTicketPairing(t *testing.T) {
	u, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	port := u.LocalAddr().(*net.UDPAddr).Port
	u.Close()
	a, b := t.TempDir(), t.TempDir()
	show := cmd(a, "pair", "--ticket", "--name", "laptop", "--json")
	show.Env = append(show.Env, fmt.Sprintf("HALYARD_PEER_PORT=%d", port))
	var showErr, showOut syncBuffer
	show.Stderr, show.Stdout = &showErr, &showOut
	if err := show.Start(); err != nil {
		t.Fatal(err)
	}
	defer show.Process.Kill()
	var ticket string
	for deadline := time.Now().Add(15 * time.Second); ticket == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if m := ticketRE.FindStringSubmatch(showErr.String()); m != nil {
			ticket = m[1]
		}
		if strings.Contains(showErr.String(), "no network address") {
			t.Skip("no network interface to put in a ticket")
		}
	}
	if ticket == "" {
		t.Fatalf("no ticket printed:\n%s", showErr.String())
	}
	out, errOut, rc := runCLI(t, b, "pair", ticket, "--name", "desk", "--json")
	if rc != 0 || jsonObj(t, out)["name"] != "desk" {
		t.Fatalf("pair <ticket>: %d %s %s", rc, out, errOut)
	}
	if err := show.Wait(); err != nil || jsonObj(t, showOut.String())["name"] != "laptop" {
		t.Fatalf("pair --ticket: %v %s %s", err, showOut.String(), showErr.String())
	}
	if _, _, rc := runCLI(t, t.TempDir(), "pair", ticket); rc == 0 {
		t.Fatal("a used ticket paired again")
	}
}
