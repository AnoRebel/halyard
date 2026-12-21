package engine

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/plugin"
)

var (
	testPluginOnce sync.Once
	testPlugin     []byte
	testPluginErr  error
	// pluginCache keeps the compiled test plugin for the whole run: under
	// -race, wazero takes about 40 s to compile it.
	pluginCache string
)

func TestMain(m *testing.M) {
	code := m.Run()
	if pluginCache != "" {
		os.RemoveAll(pluginCache)
	}
	os.Exit(code)
}

// buildTestPlugin builds testdata/plugin for wasip1 (once per run).
func buildTestPlugin(t *testing.T) []byte {
	t.Helper()
	testPluginOnce.Do(func() {
		dir, err := os.MkdirTemp("", "engine-plugin")
		if err != nil {
			testPluginErr = err
			return
		}
		defer os.RemoveAll(dir)
		if pluginCache, err = os.MkdirTemp("", "engine-plugin-cache"); err != nil {
			testPluginErr = err
			return
		}
		out := filepath.Join(dir, "p.wasm")
		cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "./testdata/plugin")
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
		if b, err := cmd.CombinedOutput(); err != nil {
			testPluginErr = err
			t.Log(string(b))
			return
		}
		if testPlugin, testPluginErr = os.ReadFile(out); testPluginErr != nil {
			return
		}
		// Compile into the cache now, before any test starts its clock.
		ctx := context.Background()
		p, err := plugin.Load(ctx, "warm", testPlugin, nil, plugin.Limits{CacheDir: pluginCache}, nil)
		if err != nil {
			testPluginErr = err
			return
		}
		p.Close(ctx)
	})
	if testPluginErr != nil {
		t.Fatal(testPluginErr)
	}
	return testPlugin
}

// pluginEngine starts an engine running the test plugin with caps,
// configured with cfg.
func pluginEngine(t *testing.T, caps []string, cfg map[string]any, opts ...func(*Config)) (*Engine, *plugin.Plugin) {
	t.Helper()
	ctx := context.Background()
	m := plugin.NewManager(plugin.OpenStore(t.TempDir()))
	m.Logf = t.Logf
	cs, err := plugin.ParseCaps(caps)
	if err != nil {
		t.Fatal(err)
	}
	host := plugin.FSMethods()
	maps.Copy(host, plugin.NetMethods())
	maps.Copy(host, plugin.BlobMethods())
	p, err := plugin.Load(ctx, "t", buildTestPlugin(t), cs, plugin.Limits{CacheDir: pluginCache}, host)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Call(ctx, "config", cfg, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Registry.Add(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(ctx) })
	c := Config{StateDir: t.TempDir(), FileKeyStore: true, Chunking: small, Plugins: m, Overlays: []OverlaySource{}}
	for _, o := range opts {
		o(&c)
	}
	e, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, p
}

func hooksOf(t *testing.T, p *plugin.Plugin) []plugin.SessionInfo {
	t.Helper()
	var hs []plugin.SessionInfo
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := p.Call(context.Background(), "hooks", nil, &hs); err != nil {
			t.Fatal(err)
		}
		if len(hs) > 0 {
			return hs
		}
		time.Sleep(20 * time.Millisecond)
	}
	return hs
}

func TestPluginDiscovery(t *testing.T) {
	a, p := pluginEngine(t, []string{"discovery:provide"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second) // after loading: slow under -race
	defer cancel()
	b := newEngine(t)
	ln, err := b.Listen(ctx, "lan:127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: t.TempDir()})
	if err := p.Call(ctx, "config", map[string]any{"peers": []map[string]any{{"name": "lab-box", "addrs": []string{ln.Addr().String()}}}}, nil); err != nil {
		t.Fatal(err)
	}
	peers, err := a.OverlayPeers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 || peers[0].ID != b.Identity().ID() || peers[0].Source != "plugin:t" {
		t.Fatalf("%+v", peers)
	}
}

func TestPluginTransport(t *testing.T) {
	buildTestPlugin(t) // compiles the plugin before the clock starts
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a, _ := pluginEngine(t, []string{"transport:scheme:echo", "net:dial:127.0.0.1:0"}, nil)
	b := newEngine(t)
	pair(t, a, b)
	ln, _ := b.Listen(ctx, "")
	addr := ln.Addr().String()
	// net:dial names the exact address: restart a with it.
	a.Close()
	a, _ = pluginEngine(t, []string{"transport:scheme:echo", "net:dial:" + addr}, nil, func(c *Config) { c.StateDir = a.StateDir() })
	dest := t.TempDir()
	got := make(chan SessionInfo, 1)
	go func() { i, _ := b.ReceiveOnce(ctx, ln, ReceiveOptions{Dest: dest}); got <- i }()
	src := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(src, []byte(strings.Repeat("through a plugin ", 4000)), 0o644)
	if _, err := a.Send(ctx, SendRequest{Paths: []string{src}, Mode: "transport", To: []Target{{Peer: "b", Addr: "plugin:echo://" + addr}}}); err == nil {
		if f, _ := a.Wait(ctx, a.Sessions()[0].ID); f.State == StateCompleted {
			t.Fatal("a non-e2e session used a plugin transport")
		}
	}
	info, err := a.Send(ctx, SendRequest{Paths: []string{src}, To: []Target{{Peer: "b", Addr: "plugin:echo://" + addr}}})
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, info.ID); f.State != StateCompleted || f.Path != "plugin" {
		t.Fatalf("sender: %+v", f)
	}
	if r := <-got; r.State != StateCompleted {
		t.Fatalf("receiver: %+v", r)
	}
	if b1, _ := os.ReadFile(filepath.Join(dest, "note.txt")); len(b1) != 4000*len("through a plugin ") {
		t.Fatalf("received %d bytes", len(b1))
	}
}

func TestPluginAcceptTransformHookStore(t *testing.T) {
	store := t.TempDir()
	a, ap := pluginEngine(t, []string{"manifest:transform", "session:hook:*"}, nil)
	b, bp := pluginEngine(t, []string{"auth:check", "storage:backend", "session:hook:done", "fs:write:" + store},
		map[string]any{"deny": []string{a.Identity().ID()}, "store_dir": store})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) // after loading: slow under -race
	defer cancel()
	pair(t, a, b)
	recv := t.TempDir()
	if err := b.SetReceiveSettings(ReceiveSettings{Dest: recv, Store: "t"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "batch")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep me"), 0o644)
	os.WriteFile(filepath.Join(dir, "scratch.tmp"), []byte("drop me"), 0o644)

	send := func() SessionInfo {
		ln, _ := b.Listen(ctx, "")
		go b.ReceiveOnce(ctx, ln, ReceiveOptions{UseSettings: true})
		info, err := a.Send(ctx, SendRequest{Paths: []string{dir}, To: []Target{{Peer: "b", Addr: ln.Addr().String()}}})
		if err != nil {
			t.Fatal(err)
		}
		f, _ := a.Wait(ctx, info.ID)
		return f
	}
	if f := send(); f.State == StateCompleted {
		t.Fatalf("the auth plugin's refusal was ignored: %+v", f)
	}
	bp.Call(ctx, "config", map[string]any{"deny": []string{}, "store_dir": store}, nil) // allow now
	if f := send(); f.State != StateCompleted {
		t.Fatalf("send: %+v", f)
	}
	// The transform dropped scratch.tmp; the storage plugin took keep.txt.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if b1, err := os.ReadFile(filepath.Join(store, "batch", "keep.txt")); err == nil && string(b1) == "keep me" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("storage plugin never got keep.txt")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(store, "batch", "scratch.tmp")); err == nil {
		t.Fatal("transform didn't drop scratch.tmp")
	}
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(recv, "batch", "keep.txt")); os.IsNotExist(err) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(recv, "batch", "keep.txt")); !os.IsNotExist(err) {
		t.Fatal("stored file still in the receive folder")
	}
	var sent, got bool
	for _, h := range hooksOf(t, ap) {
		sent = sent || (h.Event == "done" && h.Direction == "send")
	}
	for _, h := range hooksOf(t, bp) {
		got = got || (h.Event == "done" && h.Direction == "receive")
	}
	if !sent || !got {
		t.Fatalf("hooks: sender %v receiver %v", sent, got)
	}
}
