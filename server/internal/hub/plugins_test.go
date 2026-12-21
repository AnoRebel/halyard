package hub

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/server/internal/config"
)

// withPlugin installs testdata/plugin (signed by a fresh key) in the
// hub's data dir, approves it and starts it.
// testPlugin builds testdata/plugin once for the package, with one
// compilation cache: under -race each takes tens of seconds.
var testPlugin = sync.OnceValues(func() (code []byte, cacheDir string) {
	dir, err := os.MkdirTemp("", "hub-plugin-test")
	if err != nil {
		panic(err)
	}
	wasm := filepath.Join(dir, "plugin.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", wasm, "./testdata/plugin")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		panic(string(b))
	}
	code, _ = os.ReadFile(wasm)
	return code, filepath.Join(dir, "cache") // ponytail: left in the temp dir (shared by tests)
})

func withPlugin(t *testing.T, e *env) *plugin.Manager {
	t.Helper()
	dir := t.TempDir()
	code, cache := testPlugin()
	if err := os.WriteFile(filepath.Join(dir, "plugin.wasm"), code, 0o644); err != nil {
		t.Fatal(err)
	}
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256(code)
	raw, _ := json.Marshal(plugin.Manifest{Name: "t", Version: "1.0.0", ABI: plugin.ABI,
		Publisher: base64.StdEncoding.EncodeToString(pub), SHA256: hex.EncodeToString(sum[:]),
		Capabilities: []string{"auth:check", "storage:backend", "storage:namespace:drops"}})
	sig, _ := plugin.SignManifest(key, raw)
	os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0o644)
	os.WriteFile(filepath.Join(dir, "plugin.json.sig"), []byte(sig), 0o644)
	st := plugin.OpenStore(e.dir)
	p, err := plugin.ReadPackage(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Install(p); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Approve("t"); err != nil {
		t.Fatal(err)
	}
	m := plugin.NewManager(st)
	m.Limits.CacheDir = cache
	m.Logf = t.Logf
	m.Start(context.Background())
	if m.Registry.Get("t") == nil {
		t.Fatal("plugin didn't start")
	}
	t.Cleanup(func() { m.Registry.Remove(context.Background(), "t") })
	e.hub.SetPlugins(m)
	return m
}

func TestPluginRefusesSignIn(t *testing.T) {
	e := start(t, config.Defaults(config.SelfHost))
	m := withPlugin(t, e)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second) // after the plugin compiled
	defer cancel()
	alice, bob := newID(), newID()
	if err := m.Registry.Get("t").Call(ctx, "deny", []string{alice.ID()}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := rendezvous.Dial(ctx, e.url, alice, ""); code(err) != proto.CodeForbidden {
		t.Fatalf("refused device signed in: %v", err)
	}
	dial(t, ctx, e.url, bob, "")
}

func TestPluginDropStorage(t *testing.T) {
	cfg := config.Defaults(config.SelfHost)
	cfg.Plugins = config.Plugins{Enabled: true, DropStorage: "t"}
	e := start(t, cfg)
	m := withPlugin(t, e)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second) // after the plugin compiled
	defer cancel()
	alice, bob := newID(), newID()
	a, b := dial(t, ctx, e.url, alice, ""), dial(t, ctx, e.url, bob, "")
	data := bytes.Repeat([]byte("sealed "), 30_000) // 210 KB
	d, err := a.CreateDrop(ctx, int64(len(data)), bob.ID(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := rendezvous.UploadDrop(ctx, nil, d, bytes.NewReader(data), int64(len(data)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "drops", d.ID)); !os.IsNotExist(err) {
		t.Fatal("finished drop still on disk")
	}
	var n int
	if err := m.Registry.Get("t").Call(ctx, "count", nil, &n); err != nil || n != 1 {
		t.Fatalf("plugin holds %d drops: %v", n, err)
	}
	l, err := b.ListDrops(ctx)
	if err != nil || len(l) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	path := filepath.Join(t.TempDir(), "drop")
	os.WriteFile(path, data[:5000], 0o600) // resumes with a range
	if err := rendezvous.DownloadDrop(ctx, nil, l[0].URL, path, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) {
		t.Fatalf("downloaded %d bytes, differs", len(got))
	}
	if err := b.DeleteDrop(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if res, _ := http.Get(d.URL); res.StatusCode != http.StatusNotFound {
		t.Fatal("deleted drop served:", res.Status)
	}
	if err := m.Registry.Get("t").Call(ctx, "count", nil, &n); err != nil || n != 0 {
		t.Fatalf("plugin still holds %d drops: %v", n, err)
	}
}
