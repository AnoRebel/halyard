package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var probe []byte // testdata/probe built for wasip1

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "plugin-test")
	if err != nil {
		panic(err)
	}
	out := filepath.Join(dir, "probe.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "./testdata/probe")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		panic(string(b))
	}
	if probe, err = os.ReadFile(out); err != nil {
		panic(err)
	}
	// One compile cache for the whole package: compiling a Go plugin takes
	// tens of seconds under -race, and every test loads the same few.
	testCache = filepath.Join(dir, "cache")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// testCache is the package's shared compilation cache (see TestMain).
var testCache string

// testManager is NewManager with the shared compilation cache.
func testManager(st *Store) *Manager {
	m := NewManager(st)
	m.Limits.CacheDir = testCache
	return m
}

func load(t *testing.T, caps []string, l Limits) *Plugin {
	t.Helper()
	if l.CacheDir == "" {
		l.CacheDir = testCache
	}
	cs, err := ParseCaps(caps)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Load(context.Background(), "probe", probe, cs, l, FSMethods())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	return p
}

func add(t *testing.T, p *Plugin) {
	t.Helper()
	var n int
	if err := p.Call(context.Background(), "add", map[string]int{"A": 2, "B": 3}, &n); err != nil || n != 5 {
		t.Fatalf("add: %d %v", n, err)
	}
}

func TestFaultsAreIsolated(t *testing.T) {
	p := load(t, nil, Limits{CallTimeout: 300 * time.Millisecond, MemoryPages: 512})
	add(t, p)
	for _, m := range []string{"boom", "spin", "hog", "big"} {
		start := time.Now()
		err := p.Call(context.Background(), m, nil, nil)
		var f *Fault
		if !errors.As(err, &f) {
			t.Fatalf("%s: want a fault, got %v", m, err)
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("%s took %v", m, time.Since(start))
		}
		add(t, p) // restarted, still serving
	}
}

func TestNoAmbientAuthority(t *testing.T) {
	p := load(t, nil, Limits{})
	var r struct {
		Env int  `json:"env"`
		FS  bool `json:"fs"`
	}
	if err := p.Call(context.Background(), "env", nil, &r); err != nil {
		t.Fatal(err)
	}
	if r.Env != 0 || r.FS {
		t.Fatalf("plugin sees environment %d / filesystem %v", r.Env, r.FS)
	}
}

func TestMethodErrors(t *testing.T) {
	p := load(t, nil, Limits{})
	if err := p.Call(context.Background(), "nosuch", nil, nil); err == nil || !strings.Contains(err.Error(), "unknown method") {
		t.Fatalf("unknown plugin method: %v", err)
	}
	err := p.Call(context.Background(), "host", map[string]any{"method": "nosuch"}, nil)
	if err == nil || !strings.Contains(err.Error(), `unknown host method "nosuch"`) {
		t.Fatalf("unknown host method: %v", err)
	}
	add(t, p)
}

// module builds a minimal module exporting the ABI functions, with
// halyard_abi returning abi; noCall leaves out halyard_call, noMem the
// memory. Its halyard_call answers an empty (malformed) response.
func module(abi byte, noCall bool, noMem ...bool) []byte {
	sec := func(id byte, body ...byte) []byte { return append([]byte{id, byte(len(body))}, body...) }
	exp := func(name string, kind, idx byte) []byte {
		return append(append([]byte{byte(len(name))}, name...), kind, idx)
	}
	exports := append(exp("halyard_abi", 0, 0), exp("halyard_alloc", 0, 1)...)
	n := byte(2)
	if !noCall {
		exports, n = append(exports, exp("halyard_call", 0, 2)...), n+1
	}
	mem := len(noMem) == 0 || !noMem[0]
	if mem {
		exports, n = append(exports, exp("memory", 2, 0)...), n+1
	}
	b := []byte{0, 'a', 's', 'm', 1, 0, 0, 0}
	b = append(b, sec(1, 3, 0x60, 0, 1, 0x7f, 0x60, 1, 0x7f, 1, 0x7f, 0x60, 2, 0x7f, 0x7f, 1, 0x7e)...)
	b = append(b, sec(3, 3, 0, 1, 2)...)
	if mem {
		b = append(b, sec(5, 1, 0, 1)...)
	}
	b = append(b, sec(7, append([]byte{n}, exports...)...)...)
	b = append(b, sec(10, 3, 4, 0, 0x41, abi, 0x0b, 4, 0, 0x41, 0, 0x0b, 4, 0, 0x42, 0, 0x0b)...)
	return b
}

func TestABICheck(t *testing.T) {
	ctx := context.Background()
	if p, err := Load(ctx, "tiny", module(1, false), nil, Limits{CacheDir: testCache}, nil); err != nil {
		t.Fatalf("v1 module refused: %v", err)
	} else {
		p.Close(ctx)
	}
	_, err := Load(ctx, "future", module(2, false), nil, Limits{CacheDir: testCache}, nil)
	if err == nil || !strings.Contains(err.Error(), "halyard.plugin/v2") || !strings.Contains(err.Error(), ABI) {
		t.Fatalf("ABI mismatch: %v", err)
	}
	if _, err := Load(ctx, "half", module(1, true), nil, Limits{CacheDir: testCache}, nil); err == nil || !strings.Contains(err.Error(), "halyard_call") {
		t.Fatalf("missing export: %v", err)
	}
	if _, err := Load(ctx, "nomem", module(1, false, true), nil, Limits{CacheDir: testCache}, nil); err == nil || !strings.Contains(err.Error(), "memory") {
		t.Fatalf("module without memory: %v", err)
	}
	if _, err := Load(ctx, "junk", []byte("not wasm"), nil, Limits{CacheDir: testCache}, nil); err == nil {
		t.Fatal("junk loaded")
	}
}

func TestParseCaps(t *testing.T) {
	cs, err := ParseCaps([]string{"fs:read:/data/in", "net:dial:example.org:443", "session:hook:done", "manifest:transform", "transport:scheme:echo"})
	if err != nil || len(cs) != 5 || !cs.Has("session:hook", "done") || cs.Has("session:hook", "failed") {
		t.Fatalf("%v %v", cs, err)
	}
	for _, bad := range []string{"fs:read:relative/dir", "net:dial:example.org", "root", "manifest:transform:x", "fs:read:", "storage:namespace:..", "storage:namespace:a/b"} {
		if _, err := ParseCaps([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// A namespace approved some other way still can't leave the data folder.
	p := &Plugin{data: t.TempDir(), Caps: Caps{{"storage:namespace", ".."}}}
	if _, _, err := p.storageDir([]byte(`{"namespace":".."}`)); err != ErrDenied {
		t.Fatalf("namespace ..: %v", err)
	}
	all, _ := ParseCaps([]string{"session:hook:*"})
	if !all.Has("session:hook", "failed") {
		t.Fatal("session:hook:* should cover every event")
	}
	if m := cs.Missing(append(cs[:1:1], Cap{"auth:check", ""})); len(m) != 1 || m[0].Kind != "auth:check" {
		t.Fatalf("missing: %v", m)
	}
}

func TestFilesAreConfined(t *testing.T) {
	base := t.TempDir()
	in, out := filepath.Join(base, "in"), filepath.Join(base, "out")
	os.MkdirAll(in, 0o755)
	os.MkdirAll(out, 0o755)
	os.WriteFile(filepath.Join(in, "a.txt"), []byte("inside"), 0o644)
	os.WriteFile(filepath.Join(out, "secret.txt"), []byte("outside"), 0o644)
	os.Symlink(out, filepath.Join(in, "escape"))

	host := func(p *Plugin, method string, params map[string]any) (json.RawMessage, error) {
		var r json.RawMessage
		err := p.Call(context.Background(), "host", map[string]any{"method": method, "params": params}, &r)
		return r, err
	}
	ro := load(t, []string{"fs:read:" + in}, Limits{})
	r, err := host(ro, "fs.read", map[string]any{"path": filepath.Join(in, "a.txt")})
	var f fsArgs
	if err != nil || json.Unmarshal(r, &f) != nil || !bytes.Equal(f.Data, []byte("inside")) {
		t.Fatalf("read inside: %s %v", r, err)
	}
	if _, err := host(ro, "fs.list", map[string]any{"path": in}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(out, "secret.txt"),
		in + "/../out/secret.txt",
		filepath.Join(in, "escape", "secret.txt"),
		"relative.txt",
	} {
		if _, err := host(ro, "fs.read", map[string]any{"path": p}); err == nil || !strings.Contains(err.Error(), "denied") {
			t.Errorf("read %s: %v", p, err)
		}
	}
	if _, err := host(ro, "fs.write", map[string]any{"path": filepath.Join(in, "new.txt"), "data": []byte("x")}); err == nil {
		t.Fatal("wrote without fs:write")
	}
	rw := load(t, []string{"fs:write:" + in}, Limits{})
	if _, err := host(rw, "fs.write", map[string]any{"path": filepath.Join(in, "sub", "new.txt"), "data": []byte("hi")}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(in, "sub", "new.txt")); string(b) != "hi" {
		t.Fatalf("written: %q", b)
	}
	if _, err := host(rw, "fs.write", map[string]any{"path": filepath.Join(in, "escape", "planted.txt"), "data": []byte("x")}); err == nil {
		t.Fatal("wrote through a symlink out of the folder")
	}
	if _, err := os.Stat(filepath.Join(out, "planted.txt")); err == nil {
		t.Fatal("file planted outside")
	}
}
