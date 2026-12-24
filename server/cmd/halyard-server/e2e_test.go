package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestEndToEnd runs the real halyard-server and halyard binaries: admin
// auth, a demo quota refusing a relayed transfer that the self-host profile
// lets through, and no file content in the server's log or data directory.
func TestEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs both binaries")
	}
	bins := t.TempDir()
	server, cli := filepath.Join(bins, "halyard-server"), filepath.Join(bins, "halyard")
	for out, pkg := range map[string]string{server: ".", cli: "github.com/AnoRebel/halyard/core/cmd/halyard"} {
		if b, err := exec.Command("go", "build", "-o", out, pkg).CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", pkg, err, b)
		}
	}
	const marker = "halyard-e2e-plaintext-marker"
	small := filepath.Join(t.TempDir(), "small.txt")
	big := filepath.Join(t.TempDir(), "big.txt")
	os.WriteFile(small, []byte(strings.Repeat(marker+"\n", 100)), 0o644) // ~3 KB
	// Random, so compression can't shrink it under the limit; the marker
	// shows up if any plaintext reaches the server.
	var bigData []byte
	for range 200 {
		chunk := make([]byte, 4096)
		rand.Read(chunk)
		bigData = append(append(bigData, chunk...), marker...)
	}
	os.WriteFile(big, bigData, 0o644) // ~800 KB
	a, b := t.TempDir(), t.TempDir()
	run := func(state string, args ...string) (string, string, int) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, cli, append([]string{"--state", state}, args...)...)
		c.Env = append(os.Environ(), "HALYARD_FILE_KEY_STORE=1", "NO_COLOR=1")
		var o, e bytes.Buffer
		c.Stdout, c.Stderr = &o, &e
		err := c.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return o.String(), e.String(), code
	}
	pair(t, cli, a, b)
	var peers []struct {
		ID     string
		Paired bool
	}
	out, _, _ := run(a, "peers", "--json", "--wait", "1ms")
	if json.Unmarshal([]byte(out), &peers) != nil {
		t.Fatalf("peers: %s", out)
	}
	peers = slices.DeleteFunc(peers, func(p struct {
		ID     string
		Paired bool
	}) bool {
		return !p.Paired // other devices on the network of whoever runs this
	})
	if len(peers) != 1 {
		t.Fatalf("%d paired devices", len(peers))
	}
	relayPeer := "b@relay:" + peers[0].ID

	for _, tc := range []struct {
		profile string
		bigOK   bool
	}{{"demo", false}, {"self-host", true}} {
		t.Run(tc.profile, func(t *testing.T) {
			data := t.TempDir()
			addr := freeAddr(t)
			var log syncBuffer
			srv := exec.Command(server)
			srv.Env = append(os.Environ(),
				"HALYARD_SERVER_PROFILE="+tc.profile, "HALYARD_SERVER_LISTEN="+addr, "HALYARD_SERVER_STUN_LISTEN=",
				"HALYARD_SERVER_DATA_DIR="+data, "HALYARD_SERVER_ADMIN_TOKEN=e2e-admin")
			if tc.profile == "demo" {
				srv.Env = append(srv.Env, "HALYARD_SERVER_QUOTA_SESSION_BYTES=200KB")
			}
			srv.Stdout, srv.Stderr = &log, &log
			if err := srv.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { srv.Process.Kill(); srv.Wait() }()
			base := "http://" + addr
			waitHTTP(t, base+"/healthz")

			for tok, want := range map[string]int{"": 401, "wrong": 401, "e2e-admin": 200} {
				req, _ := http.NewRequest("GET", base+"/v1/admin/bans", nil)
				if tok != "" {
					req.Header.Set("Authorization", "Bearer "+tok)
				}
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != want {
					t.Fatalf("admin with token %q: %d, want %d", tok, res.StatusCode, want)
				}
			}

			ws := "ws://" + addr + "/v1/ws"
			dest := t.TempDir()
			recv := exec.Command(cli, "--state", b, "recv", "--server", ws, "--listen", freeAddr(t), "--dest", dest, "--keep")
			recv.Env = append(os.Environ(), "HALYARD_FILE_KEY_STORE=1", "NO_COLOR=1")
			stderr, _ := recv.StderrPipe()
			if err := recv.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { recv.Process.Kill(); recv.Wait() }()
			sc := bufio.NewScanner(stderr)
			for sc.Scan() && !strings.Contains(sc.Text(), "Waiting for transfers") {
			}
			go io.Copy(io.Discard, stderr)

			if out, errOut, code := run(a, "send", "--server", ws, "--peer", relayPeer, small, "--json"); code != 0 || !strings.Contains(out, `"path": "relay"`) && !strings.Contains(out, `"path":"relay"`) {
				t.Fatalf("small relayed send: %d %s %s", code, out, errOut)
			}
			out, errOut, code := run(a, "send", "--server", ws, "--peer", relayPeer, big, "--json")
			if tc.bigOK != (code == 0) {
				t.Fatalf("big relayed send on %s: exit %d\n%s\n%s", tc.profile, code, out, errOut)
			}
			if !tc.bigOK && !strings.Contains(strings.ToLower(out+errOut), "limit") {
				t.Fatalf("quota refusal does not say why:\n%s\n%s", out, errOut)
			}
			want := []string{"small.txt"}
			if tc.bigOK {
				want = append(want, "big.txt")
			}
			for _, f := range want {
				src, _ := os.ReadFile(filepath.Join(filepath.Dir(map[string]string{"small.txt": small, "big.txt": big}[f]), f))
				if got, _ := os.ReadFile(filepath.Join(dest, f)); !bytes.Equal(got, src) {
					t.Fatalf("%s did not arrive intact", f)
				}
			}

			// Opacity: the server saw ciphertext only.
			if strings.Contains(log.String(), marker) {
				t.Fatal("file content in the server log")
			}
			filepath.Walk(data, func(p string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() {
					if b, _ := os.ReadFile(p); bytes.Contains(b, []byte(marker)) {
						t.Errorf("file content stored in %s", p)
					}
				}
				return nil
			})
		})
	}
}

// pair pairs state dirs a and b over loopback; a calls b "b".
func pair(t *testing.T, cli, a, b string) {
	t.Helper()
	addr := freeAddr(t)
	offer := exec.Command(cli, "--state", b, "pair", "--addr", addr, "--name", "a")
	offer.Env = append(os.Environ(), "HALYARD_FILE_KEY_STORE=1", "NO_COLOR=1")
	stderr, _ := offer.StderrPipe()
	if err := offer.Start(); err != nil {
		t.Fatal(err)
	}
	code := ""
	sc := bufio.NewScanner(stderr)
	re := regexp.MustCompile(`\d{4}-\d{4}`)
	for sc.Scan() && code == "" {
		code = re.FindString(sc.Text())
	}
	go io.Copy(io.Discard, stderr)
	join := exec.Command(cli, "--state", a, "pair", code, "--addr", addr, "--name", "b")
	join.Env = offer.Env
	if out, err := join.CombinedOutput(); err != nil {
		t.Fatalf("pair: %v %s", err, out)
	}
	if err := offer.Wait(); err != nil {
		t.Fatal("pair offer:", err)
	}
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func waitHTTP(t *testing.T, url string) {
	for range 100 {
		if res, err := http.Get(url); err == nil {
			res.Body.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("server did not start")
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }
