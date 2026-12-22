package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func buildExample(t *testing.T, name string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), name+".wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "../../examples/plugins/"+name)
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	b, _ := os.ReadFile(out)
	return b
}

// startExample runs wasm as a managed plugin with caps.
func startExample(t *testing.T, name string, wasm []byte, caps ...string) (*Manager, *Plugin) {
	t.Helper()
	ctx := context.Background()
	m := testManager(OpenStore(t.TempDir()))
	cs, err := ParseCaps(caps)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Load(ctx, name, wasm, cs, Limits{CacheDir: testCache}, m.methods())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Registry.Add(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Registry.Remove(ctx, name) })
	return m, p
}

func TestExamplePeerList(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "peers.txt"), []byte("lab 10.0.0.5:47474  # the lab box\n# nothing here\nnas 10.0.0.6:47474 echo://10.0.0.6:9000\n"), 0o644)
	_, p := startExample(t, "peerlist", buildExample(t, "peerlist"), "discovery:provide", "fs:read:"+dir)
	peers, err := Discovery{p}.Peers(context.Background())
	if err != nil || len(peers) != 2 || peers[0].Name != "lab" || len(peers[1].Endpoints) != 2 {
		t.Fatalf("%+v %v", peers, err)
	}
}

func TestExampleEcho(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	addr := ln.Addr().String()
	m, _ := startExample(t, "echo", buildExample(t, "echo"), "transport:scheme:echo", "net:dial:"+addr)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Transport{m.Registry}.Dial(ctx, "echo://"+addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	msg := strings.Repeat("over the plugin ", 50_000) // 800 KB: several send/recv rounds
	go c.Write([]byte(msg))
	got := make([]byte, len(msg))
	c.SetReadDeadline(time.Now().Add(8 * time.Second))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != msg {
		t.Fatalf("echoed %d bytes, %v", len(got), err)
	}
	// Deadlines change while a read waits, and a passed write deadline
	// stops a write.
	read := make(chan error)
	go func() { _, err := c.Read(make([]byte, 1)); read <- err }()
	c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if err := <-read; !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read past its deadline: %v", err)
	}
	c.SetWriteDeadline(time.Now().Add(-time.Second))
	if n, err := c.Write([]byte("late")); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("write past its deadline: %d %v", n, err)
	}
	if _, err := (Transport{m.Registry}).Dial(ctx, "echo://127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("dialed an address it may not: %v", err)
	}
}

// The AssemblyScript example is built by `bun run --cwd packages/plugin-sdk
// build:examples` (CI does it first).
func TestExampleAssemblyScriptHook(t *testing.T) {
	wasm, err := os.ReadFile("../../../packages/plugin-sdk/examples/hook/build/plugin.wasm")
	if err != nil {
		t.Skip("AssemblyScript example not built: bun run --cwd packages/plugin-sdk build:examples")
	}
	m, _ := startExample(t, "hook", wasm, "session:hook:*")
	var mu sync.Mutex
	var logs []string
	m.Logf = func(f string, a ...any) { mu.Lock(); logs = append(logs, fmt.Sprintf(f, a...)); mu.Unlock() }
	if errs := Hook(context.Background(), m.Registry, SessionInfo{Event: "done", Session: "s1", Bytes: 42}); len(errs) != 0 {
		t.Fatal(errs)
	}
	if err := m.Registry.Get("hook").Call(context.Background(), "nosuch", nil, nil); err == nil || !strings.Contains(err.Error(), "unknown method") {
		t.Fatalf("unknown method: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(logs) == 0 || !strings.Contains(logs[0], `plugin hook: transfer finished: {"event":"done","session":"s1"`) {
		t.Fatalf("hook log: %q", logs)
	}
}
