package plugin

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type publisher struct{ key ed25519.PrivateKey }

func newPublisher(t *testing.T) publisher {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return publisher{k}
}

func (pb publisher) pub() string {
	return base64.StdEncoding.EncodeToString(pb.key.Public().(ed25519.PublicKey))
}

// pack writes a signed package to a new folder; edit may change the
// manifest before it's signed.
func (pb publisher) pack(t *testing.T, version string, caps []string, edit ...func(*Manifest)) string {
	t.Helper()
	sum := sha256.Sum256(probe)
	m := Manifest{Name: "probe", Version: version, ABI: ABI, Publisher: pb.pub(), Capabilities: caps, SHA256: hex.EncodeToString(sum[:])}
	for _, e := range edit {
		e(&m)
	}
	raw, _ := json.Marshal(m)
	sig, err := SignManifest(pb.key, raw)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0o644)
	os.WriteFile(filepath.Join(dir, "plugin.json.sig"), []byte(sig), 0o644)
	os.WriteFile(filepath.Join(dir, "plugin.wasm"), probe, 0o644)
	return dir
}

func mustPkg(t *testing.T, dir string) *Package {
	t.Helper()
	p, err := ReadPackage(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPackageChecks(t *testing.T) {
	a, b := newPublisher(t), newPublisher(t)
	dir := a.pack(t, "1.0.0", []string{"discovery:provide"})
	if _, err := ReadPackage(dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "plugin.wasm"), append(append([]byte{}, probe...), 0), 0o644)
	if _, err := ReadPackage(dir); !errors.Is(err, ErrTampered) {
		t.Fatalf("tampered wasm: %v", err)
	}
	forged := a.pack(t, "1.0.0", nil, func(m *Manifest) { m.Publisher = b.pub() }) // signed by a, names b
	if _, err := ReadPackage(forged); !errors.Is(err, ErrBadSig) {
		t.Fatalf("forged publisher: %v", err)
	}
	edited := a.pack(t, "1.0.0", nil)
	raw, _ := os.ReadFile(filepath.Join(edited, "plugin.json"))
	os.WriteFile(filepath.Join(edited, "plugin.json"), []byte(strings.Replace(string(raw), `"capabilities":null`, `"capabilities":["fs:write:/"]`, 1)), 0o644)
	if _, err := ReadPackage(edited); !errors.Is(err, ErrBadSig) {
		t.Fatalf("edited manifest: %v", err)
	}
	for _, e := range []func(*Manifest){
		func(m *Manifest) { m.ABI = "halyard.plugin/v9" },
		func(m *Manifest) { m.Name = "../evil" },
		func(m *Manifest) { m.Capabilities = []string{"root"} },
	} {
		if _, err := ReadPackage(a.pack(t, "1.0.0", nil, e)); err == nil {
			t.Error("accepted")
		}
	}
}

func TestLifecycle(t *testing.T) {
	ctx := context.Background()
	a, b := newPublisher(t), newPublisher(t)
	st := OpenStore(t.TempDir())
	in, err := st.Install(mustPkg(t, a.pack(t, "1.0.0", []string{"discovery:provide"})))
	if err != nil || in.Enabled || len(in.Approved) != 0 || len(in.Pending) != 1 || in.Fingerprint != Fingerprint(a.pub()) {
		t.Fatalf("installed: %+v %v", in, err)
	}
	if _, err := st.Install(mustPkg(t, a.pack(t, "1.0.0", nil))); err == nil {
		t.Fatal("installed twice")
	}
	if _, err := st.SetEnabled("probe", true, ""); err == nil {
		t.Fatal("enabled before approval")
	}
	if in, err = st.Approve("probe"); err != nil || !in.Enabled || len(in.Pending) != 0 {
		t.Fatalf("approve: %+v %v", in, err)
	}

	m := testManager(st)
	m.Start(ctx)
	if m.Registry.Get("probe") == nil || len(m.Registry.With("discovery:provide", "")) != 1 {
		t.Fatal("not loaded")
	}

	if _, err := st.Update(mustPkg(t, b.pack(t, "1.1.0", []string{"discovery:provide"}))); !errors.Is(err, ErrPinned) {
		t.Fatalf("update by another key: %v", err)
	}
	if _, err := st.Update(mustPkg(t, a.pack(t, "1.0.0", []string{"discovery:provide"}))); err == nil {
		t.Fatal("same version accepted as update")
	}
	if in, err = st.Update(mustPkg(t, a.pack(t, "1.1.0", []string{"discovery:provide"}))); err != nil || !in.Enabled || in.Version != "1.1.0" || in.Staged != nil {
		t.Fatalf("plain update: %+v %v", in, err)
	}
	in, err = st.Update(mustPkg(t, a.pack(t, "1.2.0", []string{"discovery:provide", "auth:check"})))
	if err != nil || in.Enabled || in.Version != "1.1.0" || in.Staged == nil || in.Staged.Version != "1.2.0" ||
		len(in.Pending) != 1 || in.Pending[0] != "auth:check" {
		t.Fatalf("update asking for more: %+v %v", in, err)
	}
	if err := m.Enable(ctx, "probe"); err == nil {
		t.Fatal("enabled with a capability pending")
	}
	if in, err = st.Approve("probe"); err != nil || !in.Enabled || in.Version != "1.2.0" || in.Staged != nil {
		t.Fatalf("approve update: %+v %v", in, err)
	}

	if err := st.Remove("probe"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(st.dir, "probe")); !os.IsNotExist(err) {
		t.Fatal("files left after remove")
	}
	if l, _ := st.List(); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestAutoDisable(t *testing.T) {
	ctx := context.Background()
	a := newPublisher(t)
	st := OpenStore(t.TempDir())
	st.Install(mustPkg(t, a.pack(t, "1.0.0", nil)))
	st.Approve("probe")
	m := testManager(st)
	var logged []string
	m.Logf = func(f string, args ...any) { logged = append(logged, f) }
	m.Start(ctx)
	p := m.Registry.Get("probe")
	p.Call(ctx, "boom", nil, nil)
	add(t, p) // a success resets the count
	for range MaxFaults {
		p.Call(ctx, "boom", nil, nil)
	}
	deadline := time.Now().Add(5 * time.Second)
	for m.Registry.Get("probe") != nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	in, _ := st.Get("probe")
	if m.Registry.Get("probe") != nil || in.Enabled || !strings.Contains(in.Error, "failures in a row") || len(logged) < MaxFaults {
		t.Fatalf("not turned off: %+v %d logs", in, len(logged))
	}
}

func TestStorageNamespaces(t *testing.T) {
	ctx := context.Background()
	a := newPublisher(t)
	st := OpenStore(t.TempDir())
	st.Install(mustPkg(t, a.pack(t, "1.0.0", []string{"storage:namespace:notes"})))
	st.Approve("probe")
	m := testManager(st)
	m.Start(ctx)
	p := m.Registry.Get("probe")
	host := func(method string, params map[string]any, out any) error {
		return p.Call(ctx, "host", map[string]any{"method": method, "params": params}, out)
	}
	if err := host("storage.put", map[string]any{"namespace": "notes", "key": "k1", "value": []byte("v1")}, nil); err != nil {
		t.Fatal(err)
	}
	var got storageArgs
	if err := host("storage.get", map[string]any{"namespace": "notes", "key": "k1"}, &got); err != nil || string(got.Value) != "v1" {
		t.Fatalf("get: %+v %v", got, err)
	}
	var keys []string
	if err := host("storage.list", map[string]any{"namespace": "notes"}, &keys); err != nil || len(keys) != 1 {
		t.Fatalf("list: %v %v", keys, err)
	}
	if err := host("storage.get", map[string]any{"namespace": "other", "key": "k1"}, nil); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("other namespace: %v", err)
	}
	for _, k := range []string{"../escape", "..", "a/b"} {
		if err := host("storage.put", map[string]any{"namespace": "notes", "key": k, "value": []byte("x")}, nil); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
	if _, err := os.Stat(filepath.Join(st.DataDir("probe"), "notes", "k1")); err != nil {
		t.Fatal(err)
	}
}

// The default compile cache is emptied when installed code is replaced or
// removed, so old plugins don't keep taking space; a cache directory set
// in Limits is left to whoever set it.
func TestPruneCache(t *testing.T) {
	ctx := context.Background()
	a := newPublisher(t)
	dir := t.TempDir()
	m := NewManager(OpenStore(dir))
	cached := filepath.Join(dir, "plugins", ".cache", "compiled")
	fill := func() {
		os.MkdirAll(filepath.Dir(cached), 0o700)
		os.WriteFile(cached, []byte("x"), 0o600)
	}
	if _, err := m.Install(a.pack(t, "1.0.0", nil)); err != nil {
		t.Fatal(err)
	}
	fill()
	if _, err := m.Update(ctx, a.pack(t, "1.1.0", nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cached); !os.IsNotExist(err) {
		t.Fatal("cache kept after an update")
	}
	fill()
	if err := m.Remove(ctx, "probe"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cached); !os.IsNotExist(err) {
		t.Fatal("cache kept after a remove")
	}

	own := t.TempDir()
	m.Limits.CacheDir = own
	os.WriteFile(filepath.Join(own, "compiled"), []byte("x"), 0o600)
	m.Install(a.pack(t, "1.0.0", nil))
	m.Remove(ctx, "probe")
	if _, err := os.Stat(filepath.Join(own, "compiled")); err != nil {
		t.Fatal("cleared a cache it was given")
	}
}
