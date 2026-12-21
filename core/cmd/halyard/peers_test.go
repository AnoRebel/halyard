package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type peerJSON struct {
	Name        string `json:"name"`
	Connections []struct {
		Name        string `json:"name"`
		Error       string `json:"error"`
		Measurement *struct {
			Path      string  `json:"path"`
			LatencyMs float64 `json:"latencyMs"`
			Bytes     int64   `json:"bytes"`
		} `json:"measurement"`
	} `json:"connections"`
}

// TestPeersConnectionsAndVia: b listens on the LAN; a finds it on a (fake)
// tailnet, measures that connection while listing, tests its speed, and
// sends over it with --via.
func TestPeersConnectionsAndVia(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake tailscale CLI is a shell script")
	}
	a, b := t.TempDir(), t.TempDir()
	pairCLI(t, a, b)
	port := freeAddr(t)[len("127.0.0.1:"):]
	recv := cmd(b, "recv", "--listen", "lan:127.0.0.1:"+port, "--dest", t.TempDir())
	stderr, _ := recv.StderrPipe()
	if err := recv.Start(); err != nil {
		t.Fatal(err)
	}
	defer recv.Process.Kill()
	sc := bufio.NewScanner(stderr)
	for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
	}
	go io.Copy(io.Discard, stderr)
	fake := t.TempDir()
	os.WriteFile(filepath.Join(fake, "tailscale"), []byte("#!/bin/sh\n"+
		`echo '{"BackendState": "Running", "Peer": {"nodekey:b": {"HostName": "b-host",`+
		` "DNSName": "b-host.tail1.ts.net.", "TailscaleIPs": ["127.0.0.1"], "Online": true}}}'`+"\n"), 0o755)
	as := func(args ...string) (string, string, int) {
		c := cmd(a, args...)
		c.Env = append(c.Env, "PATH="+fake, "HALYARD_PEER_PORT="+port)
		var o, e bytes.Buffer
		c.Stdout, c.Stderr = &o, &e
		c.Run()
		return o.String(), e.String(), c.ProcessState.ExitCode()
	}
	list := func(args ...string) peerJSON {
		t.Helper()
		out, errOut, code := as(append([]string{"peers", "--source", "tailscale", "--json"}, args...)...)
		var ps []peerJSON
		if code != 0 || json.Unmarshal([]byte(out), &ps) != nil || len(ps) != 1 || len(ps[0].Connections) != 1 ||
			ps[0].Connections[0].Name != "tailscale" {
			t.Fatalf("peers %v: %d %s %s", args, code, out, errOut)
		}
		return ps[0]
	}

	if m := list().Connections[0].Measurement; m == nil || m.Path != "tailscale" || m.LatencyMs <= 0 || m.Bytes != 0 {
		t.Fatalf("latency while listing: %+v", m)
	}
	if m := list("--no-latency").Connections[0].Measurement; m != nil {
		t.Fatalf("measured with --no-latency: %+v", m)
	}
	if m := list("--test=b@tailscale").Connections[0].Measurement; m == nil || m.Bytes <= 0 {
		t.Fatalf("speed test: %+v", m)
	}
	if out, _, _ := as("peers", "--source", "tailscale"); !strings.Contains(out, "  tailscale") || !strings.Contains(out, " ms ±") {
		t.Fatalf("table:\n%s", out)
	}
	// The results above are kept: the first listing's latency, the speed test (one entry
	// for its run), and the table listing's latency. --no-latency measured nothing.
	out, errOut, code := as("peers", "--history=b", "--json")
	var h []struct {
		Connection string  `json:"connection"`
		LatencyMs  float64 `json:"latencyMs"`
		BytesPerS  float64 `json:"bytesPerSecond"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &h) != nil || len(h) != 3 || h[1].BytesPerS <= 0 || h[0].BytesPerS != 0 || h[2].BytesPerS != 0 || h[2].Connection != "tailscale" {
		t.Fatalf("history: %d %s %s", code, out, errOut)
	}
	if out, _, _ := as("peers", "--history=b"); !strings.Contains(out, "CONNECTION") || !strings.Contains(out, "tailscale") || !strings.Contains(out, "/s") {
		t.Fatalf("history table:\n%s", out)
	}
	if _, _, code := as("peers", "--history=nobody"); code != 2 {
		t.Fatalf("history of an unknown device: %d", code)
	}
	if _, errOut, code := as("peers", "--source", "tailscale", "--test=b@relay"); code != 2 || !strings.Contains(errOut, "tailscale") {
		t.Fatalf("unknown connection: %d %s", code, errOut)
	}
	if _, _, code := as("peers", "--source", "tailscale", "--test=nobody"); code != 2 {
		t.Fatalf("unknown device: %d", code)
	}
	if out, errOut, code := as("send", "--peer", "b", "--via", "tailscale", "--text", "hi", "--json"); code != 0 || jsonObj(t, out)["path"] != "tailscale" {
		t.Fatalf("send --via: %d %s %s", code, out, errOut)
	}
	if _, _, code := as("send", "--peer", "b", "--via", "relay", "--source", "tailscale", "--text", "hi"); code != 2 {
		t.Fatalf("--via with --source: %d", code)
	}

	// Unpairing asks first; without a terminal it needs --yes.
	if _, errOut, code := as("peers", "remove", "b"); code != 2 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("remove without --yes: %d %s", code, errOut)
	}
	if _, errOut, code := as("peers", "remove", "b", "--yes"); code != 0 || !strings.Contains(errOut, "Unpaired b") {
		t.Fatalf("remove: %d %s", code, errOut)
	}
	if _, _, code := as("peers", "--history=b"); code != 2 {
		t.Fatalf("still paired after remove: %d", code)
	}
	if _, _, code := as("peers", "remove", "b", "--yes"); code != 2 {
		t.Fatalf("removing an unknown device: %d", code)
	}
}

func TestSpeedText(t *testing.T) {
	for _, c := range []struct {
		speed   float64
		eta     int64
		average float64
		want    string
	}{
		{0, 0, 0, ""},
		{2048, 42, 0, "  2.0 KiB/s, 0:42 left"},
		{2048, 3725, 0, "  2.0 KiB/s, 1:02:05 left"},
		{2048, 0, 0, "  2.0 KiB/s"},
		{0, 0, 1024, "  average 1.0 KiB/s"},
	} {
		if got := speedText(c.speed, c.eta, c.average); got != c.want {
			t.Errorf("speedText(%v, %v, %v) = %q, want %q", c.speed, c.eta, c.average, got, c.want)
		}
	}
}
