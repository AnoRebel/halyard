package main

import (
	"bufio"
	"bytes"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/internal/rvstub"
)

// TestNoTelemetry runs default transfers, over the LAN and through a local
// server by one-shot code, with every halyard process under strace, and
// checks each socket destination: only loopback, local-network, multicast
// (mDNS) or overlay addresses, and no name lookups at all. Anything
// reaching a third party (analytics, telemetry, a public STUN server)
// would show up as a public address or a DNS query.
func TestNoTelemetry(t *testing.T) {
	skip := t.Skip
	if os.Getenv("HALYARD_REQUIRE_STRACE") != "" { // CI: never pass by skipping
		skip = t.Fatal
	}
	if runtime.GOOS != "linux" {
		t.Skip("strace is Linux only")
	}
	if _, err := exec.LookPath("strace"); err != nil {
		skip("strace is not installed")
	}
	if err := exec.Command("strace", "-qq", "-o", os.DevNull, "true").Run(); err != nil {
		skip("strace can't trace here:", err)
	}
	traces := t.TempDir()
	n := 0
	traced := func(state string, args ...string) *exec.Cmd {
		n++
		c := cmd(state, args...)
		out := filepath.Join(traces, strconv.Itoa(n))
		c.Args = append([]string{"strace", "-f", "-qq", "-e", "trace=connect,sendto,sendmsg,sendmmsg", "-e", "signal=none", "-o", out, "--"}, c.Args...)
		c.Path, _ = exec.LookPath("strace")
		return c
	}
	run := func(c *exec.Cmd) string {
		t.Helper()
		var o, e bytes.Buffer
		c.Stdout, c.Stderr = &o, &e
		if err := c.Run(); err != nil {
			t.Fatalf("%v: %v\n%s", c.Args, err, e.String())
		}
		return o.String()
	}
	src := filepath.Join(t.TempDir(), "report.txt")
	os.WriteFile(src, bytes.Repeat([]byte("no telemetry\n"), 5000), 0o644)

	// Over the LAN, between paired devices.
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	addr := "lan:" + freeAddr(t)
	recv := traced(b, "recv", "--listen", addr, "--dest", t.TempDir())
	stderr, _ := recv.StderrPipe()
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(stderr)
	for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
	}
	go io.Copy(io.Discard, stderr)
	if out := run(traced(a, "send", "--peer", "b@"+addr, src, "--json")); !strings.Contains(out, `"completed"`) {
		t.Fatalf("lan send: %s", out)
	}
	if err := recv.Wait(); err != nil {
		t.Fatal("lan recv:", err)
	}

	// Through a server, by one-shot code.
	stunAddr, stop, err := rvstub.STUN()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	srv := rvstub.New(rvstub.Options{STUN: stunAddr})
	defer srv.Close()
	c, d := t.TempDir(), t.TempDir()
	coder := traced(d, "recv", "--server", srv.URL(), "--listen", freeAddr(t), "--code", "--dest", t.TempDir(), "--json")
	var coderErr syncBuffer
	coder.Stderr = &coderErr
	if err := coder.Start(); err != nil {
		t.Fatal(err)
	}
	defer coder.Process.Kill()
	code := waitCode(t, &coderErr)
	if out := run(traced(c, "send", "--server", srv.URL(), "--join", code, src, "--json")); !strings.Contains(out, `"completed"`) {
		t.Fatalf("code send: %s", out)
	}
	if err := coder.Wait(); err != nil {
		t.Fatalf("code recv: %v\n%s", err, coderErr.String())
	}

	overlay := netip.MustParsePrefix("100.64.0.0/10") // Tailscale, NetBird: your own devices
	dest := regexp.MustCompile(`sin6?_port=htons\((\d+)\), (?:sin_addr=inet_addr\("([^"]+)"\)|sin6_flowinfo=[^,]*, inet_pton\(AF_INET6, "([^"]+)")`)
	seen := 0
	files, _ := filepath.Glob(filepath.Join(traces, "*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, m := range dest.FindAllStringSubmatch(string(b), -1) {
			seen++
			port, host := m[1], m[2]+m[3]
			ip, err := netip.ParseAddr(host)
			if err != nil {
				t.Fatalf("can't read address %q in %s", host, f)
			}
			ip = ip.Unmap()
			if port == "53" {
				t.Errorf("a DNS query to %s: something looked up a name", ip)
			}
			if !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() || overlay.Contains(ip)) {
				t.Errorf("a connection to %s port %s: not this device, the local network or an overlay", ip, port)
			}
		}
	}
	if seen < 4 {
		t.Fatalf("strace saw only %d socket destinations; the trace isn't working", seen)
	}
}
