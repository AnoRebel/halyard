package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	wails "github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

type host struct{}

func (host) Emit(string, ...any) bool                          { return true }
func (host) OnEvent(string, func(any)) func()                  { return func() {} }
func (host) OpenWindow(wails.WindowOptions) wails.WindowHandle { return nil }
func (host) Quit()                                             {}

// feed serves one signed release per channel and counts requests.
type feed struct {
	mu   sync.Mutex
	hits map[string]int
	srv  *httptest.Server
	pub  ed25519.PublicKey

	tamperLog, relabel atomic.Bool
}

func newFeed(t *testing.T, versions map[string]string) *feed {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	build := []byte("new build")
	a, _ := update.Sign(priv, bytes.NewReader(build))
	a.URL, a.Filename, a.Platform, a.Arch = "halyard-desktop", "halyard-desktop", runtime.GOOS, runtime.GOARCH
	log := []byte(`{"versions":[{"version":"1.1.0","actions":[{"type":"action","text":"Update your server first."}],"entries":[{"type":"added","component":"server","text":"Quotas."},{"type":"added","component":"desktop","text":"**Choose** folders."},{"type":"fixed","component":"core","text":"Sync."}]}]}`)
	ca, _ := update.Sign(priv, bytes.NewReader(log))
	ca.URL = "changelog.json"
	f := &feed{hits: map[string]int{}, pub: pub}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits[r.URL.Path]++
		f.mu.Unlock()
		ch, file := filepath.Split(strings.TrimPrefix(r.URL.Path, "/"))
		ch = strings.TrimSuffix(ch, "/")
		switch {
		case file == "latest.json" && versions[ch] != "":
			m := update.Manifest{SchemaVersion: 1, Version: versions[ch], Channel: ch, Notes: "notes " + ch,
				Artifacts: []update.Artifact{a}, Metadata: map[string]any{"changelog": ca}}
			if err := m.SignRelease(priv, update.Desktop); err != nil {
				t.Error(err)
			}
			if f.relabel.Load() {
				m.Version = "9.0.0"
			}
			json.NewEncoder(w).Encode(m)
		case file == "changelog.json":
			if f.tamperLog.Load() {
				w.Write(bytes.Replace(log, []byte("server"), []byte("router"), 1))
				return
			}
			w.Write(log)
		case file == "halyard-desktop":
			w.Write(build)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *feed) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

func service(t *testing.T, f *feed, s Settings) *Service {
	t.Helper()
	path := filepath.Join(t.TempDir(), "updates.json")
	if err := OpenStore(path).Save(s); err != nil {
		t.Fatal(err)
	}
	svc := NewService(f.srv.URL+"/{{channel}}/latest.json", f.pub, "1.0.0", "https://example.invalid/releases", path)
	svc.Eligibility = func() (bool, string) { return true, "" }
	if err := Use(svc, wails.New(host{})); err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestCheckFollowsChannelAndOff(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0", "beta": "1.2.0-beta.1"})
	svc := service(t, f, Settings{Every: Manual, Channel: Stable})
	ctx := context.Background()

	if svc.UpdateState().Checked {
		t.Fatal("checked before any check")
	}
	if st := svc.CheckForUpdate(ctx); st.Available != "1.1.0" || st.Notes != "notes stable" || st.Problem != "" || !st.Checked {
		t.Fatalf("stable: %+v", st)
	}
	if err := svc.SetUpdateSettings(Settings{Every: Manual, Channel: Beta}); err != nil {
		t.Fatal(err)
	}
	if st := svc.UpdateState(); st.Available != "" || st.Checked || st.Ready {
		t.Fatalf("channel change kept the old offer: %+v", st)
	}
	if st := svc.CheckForUpdate(ctx); st.Available != "1.2.0-beta.1" {
		t.Fatalf("beta: %+v", st)
	}
	if svc.UpdateSettings().LastChecked.IsZero() {
		t.Fatal("check not recorded")
	}

	svc.SetUpdateSettings(Settings{Every: Off, Channel: Beta})
	before := f.count("/beta/latest.json")
	if st := svc.CheckForUpdate(ctx); st.Problem == "" {
		t.Fatal("checked while updates are off")
	}
	if f.count("/beta/latest.json") != before {
		t.Fatal("contacted the server while off")
	}
}

func TestMissingManifestIsAProblem(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0"})
	svc := service(t, f, Settings{Every: Manual, Channel: Beta}) // no beta manifest
	if st := svc.CheckForUpdate(context.Background()); st.Problem == "" || st.Available != "" {
		t.Fatalf("a missing manifest read as up to date: %+v", st)
	}
}

func TestDownloadVerifyDiscard(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0"})
	svc := service(t, f, Settings{Every: Manual, Channel: Stable})
	ctx := context.Background()
	if st := svc.DownloadUpdate(ctx); st.Ready || st.Problem == "" {
		t.Fatalf("downloaded without a check: %+v", st)
	}
	svc.CheckForUpdate(ctx)
	st := svc.DownloadUpdate(ctx)
	if !st.Ready || st.Problem != "" {
		t.Fatalf("download: %+v", st)
	}
	staged := stagingDir(svc.w.DownloadedPath())
	if staged == "" {
		t.Fatalf("no staging folder for %q", svc.w.DownloadedPath())
	}
	if _, err := os.Stat(staged); err != nil {
		t.Fatal(err)
	}
	svc.DiscardUpdate()
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("discard left %s", staged)
	}
	if svc.UpdateState().Ready {
		t.Fatal("still ready after discard")
	}
	if err := svc.InstallUpdate(ctx); err == nil {
		t.Fatal("installed a discarded update")
	}
}

func TestWrongKeyRefusesDownload(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0"})
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	f.pub = other // the app pins a different key than the one that signed
	svc := service(t, f, Settings{Every: Manual, Channel: Stable})
	if st := svc.CheckForUpdate(context.Background()); st.Available != "" || st.Problem == "" {
		t.Fatalf("offered a release signed with another key: %+v", st)
	}
	if st := svc.DownloadUpdate(context.Background()); st.Ready || st.Problem == "" {
		t.Fatalf("accepted a release signed with another key: %+v", st)
	}
}

// A file Halyard signed, offered as a version it isn't, is refused when
// looking, and on Android again when downloading: the manifest is read twice.
func TestRelabelledRelease(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0"})
	ctx := context.Background()
	f.relabel.Store(true)
	svc := service(t, f, Settings{Every: Manual, Channel: Stable})
	if st := svc.CheckForUpdate(ctx); st.Available != "" || !strings.Contains(st.Problem, "not signed as this version") {
		t.Fatalf("offered: %+v", st)
	}
	if c := svc.UpdateChanges(ctx); c.Verified || c.Changelog != nil {
		t.Fatalf("showed its changes: %+v", c)
	}
	f.relabel.Store(false)
	svc.CheckForUpdate(ctx)
	f.relabel.Store(true)
	svc.phone = &Phone{Dir: filepath.Join(t.TempDir(), "update")}
	if st := svc.DownloadUpdate(ctx); st.Ready || !strings.Contains(st.Problem, "not signed as this version") {
		t.Fatalf("downloaded: %+v", st)
	}
}

func TestNotSelfUpdatable(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0"})
	path := filepath.Join(t.TempDir(), "updates.json")
	svc := NewService(f.srv.URL+"/{{channel}}/latest.json", f.pub, "1.0.0", "https://example.invalid/releases", path)
	svc.Eligibility = func() (bool, string) { return false, "not running from an AppImage" }
	Use(svc, wails.New(host{}))
	st := svc.CheckForUpdate(context.Background())
	if st.Available != "1.1.0" || st.SelfUpdate || st.ReleaseURL == "" {
		t.Fatalf("a manual install still hears about updates, with the release page: %+v", st)
	}
	if st := svc.DownloadUpdate(context.Background()); st.Ready || !strings.Contains(st.Problem, "AppImage") {
		t.Fatalf("downloaded for a copy that can't install it: %+v", st)
	}
}

func TestSettings(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		s   Settings
		due bool
	}{
		{Settings{Every: Off}, false},
		{Settings{Every: Manual}, false},
		{Settings{Every: Daily}, true},
		{Settings{Every: Daily, LastChecked: now.Add(-23 * time.Hour)}, false},
		{Settings{Every: Daily, LastChecked: now.Add(-25 * time.Hour)}, true},
		{Settings{Every: Weekly, LastChecked: now.Add(-6 * 24 * time.Hour)}, false},
		{Settings{Every: Weekly, LastChecked: now.Add(-8 * 24 * time.Hour)}, true},
	} {
		if got := c.s.Due(now); got != c.due {
			t.Errorf("%+v: due %v", c.s, got)
		}
	}
	path := filepath.Join(t.TempDir(), "u.json")
	st := OpenStore(path)
	if st.Settings() != Defaults() {
		t.Fatal("not the defaults")
	}
	if st.Save(Settings{Every: "hourly", Channel: Stable}) == nil || st.Save(Settings{Every: Daily, Channel: "nightly"}) == nil {
		t.Fatal("accepted an unknown value")
	}
	st.Save(Settings{Every: Weekly, Channel: Beta, Download: true})
	if got := OpenStore(path).Settings(); got.Every != Weekly || got.Channel != Beta || !got.Download {
		t.Fatalf("reload: %+v", got)
	}
	os.WriteFile(path, []byte("{nonsense"), 0o600)
	if OpenStore(path).Settings() != Defaults() {
		t.Fatal("a broken file should mean the defaults")
	}
}

func TestUpdateChanges(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0"})
	svc := service(t, f, Settings{Every: Manual, Channel: Stable})
	c := svc.UpdateChanges(context.Background())
	if !c.Verified || c.Changelog == nil || c.Changelog.Versions[0].Actions[0].Text != "Update your server first." {
		t.Fatalf("verified: %+v", c)
	}
	f.tamperLog.Store(true)
	if c := svc.UpdateChanges(context.Background()); c.Verified || c.Changelog != nil || c.Problem == "" {
		t.Fatalf("a tampered changelog was shown: %+v", c)
	}
}

// A found version is announced once, with a line on what's new; not when
// the user looked, or looks only by hand.
func TestAnnounce(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0"})
	ctx := context.Background()
	var got []Found
	found := func(ok bool) func(Found) bool { return func(f Found) bool { got = append(got, f); return ok } }

	svc := service(t, f, Settings{Every: Daily, Channel: Stable})
	svc.announce(ctx, found(true))
	if len(got) != 0 {
		t.Fatal("announced before a check")
	}
	svc.check(ctx)
	svc.announce(ctx, found(false)) // Do not disturb: again later
	svc.announce(ctx, found(true))
	svc.announce(ctx, found(true))
	if len(got) != 2 || got[1].Version != "1.1.0" || got[1].Body != "Choose folders.\nAnd 1 more change." {
		t.Fatalf("announced %+v", got)
	}
	if err := svc.SetUpdateSettings(Settings{Every: Daily, Channel: Stable}); err != nil || svc.UpdateSettings().Announced != "1.1.0" {
		t.Fatal("saving the settings forgot what was announced")
	}
	got = nil
	seen := service(t, f, Settings{Every: Daily, Channel: Stable})
	seen.CheckForUpdate(ctx) // the user looked
	seen.announce(ctx, found(true))
	manual := service(t, f, Settings{Every: Manual, Channel: Stable})
	manual.check(ctx)
	manual.announce(ctx, found(true))
	store := service(t, f, Settings{Every: Daily, Channel: Stable})
	store.phone, store.state.SelfUpdate = &Phone{}, false // an app store's copy
	store.check(ctx)
	store.announce(ctx, found(true))
	if len(got) != 0 {
		t.Fatalf("announced %+v", got)
	}

	// After a restart a known update is looked up again, though none is due.
	svc.state.Available = ""
	c, stop := context.WithCancel(ctx)
	defer stop()
	Start(c, svc, 0, found(true))
	for i := 0; svc.UpdateState().Available == ""; i++ {
		if i == 100 {
			t.Fatal("the known update was not looked up")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// On Android the app downloads the update itself and hands it to Android's
// installer; a copy from a store leaves updating to the store.
func TestPhoneUpdate(t *testing.T) {
	f := newFeed(t, map[string]string{"stable": "1.1.0", "beta": "1.2.0-beta.1"})
	ctx := context.Background()
	phone := func(key ed25519.PublicKey, installer string, store bool) (*Service, *[]string, string) {
		dir, installed := filepath.Join(t.TempDir(), "update"), &[]string{}
		path := filepath.Join(t.TempDir(), "updates.json")
		OpenStore(path).Save(Settings{Every: Manual, Channel: Stable})
		svc := NewService(f.srv.URL+"/{{channel}}/latest.json", key, "1.0.0", "https://example.invalid/releases", path)
		UsePhone(svc, Phone{Dir: dir, Source: func() (string, bool, error) { return installer, store, nil },
			Install: func(p string) error { *installed = append(*installed, p); return nil }})
		if err := Use(svc, wails.New(host{})); err != nil {
			t.Fatal(err)
		}
		return svc, installed, dir
	}
	left := func(dir string) int { e, _ := os.ReadDir(dir); return len(e) }

	svc, installed, dir := phone(f.pub, "com.google.android.packageinstaller", false)
	if st := svc.DownloadUpdate(ctx); st.Ready || st.Problem == "" {
		t.Fatalf("downloaded before a check: %+v", st)
	}
	svc.CheckForUpdate(ctx)
	if err := svc.InstallUpdate(ctx); err == nil {
		t.Fatal("installed without a download")
	}
	if st := svc.DownloadUpdate(ctx); !st.Ready || st.Problem != "" {
		t.Fatalf("download: %+v", st)
	}
	if err := svc.InstallUpdate(ctx); err != nil || len(*installed) != 1 {
		t.Fatalf("install: %v, handed over %v", err, *installed)
	}
	if b, _ := os.ReadFile((*installed)[0]); string(b) != "new build" || filepath.Dir((*installed)[0]) != dir {
		t.Fatalf("handed over %q from %s", b, (*installed)[0])
	}
	// Android ended the app before it installed: nothing is fetched again.
	again, _, _ := phone(f.pub, "", false)
	again.phone.Dir = dir
	again.CheckForUpdate(ctx)
	fetched := f.count("/stable/halyard-desktop")
	if st := again.DownloadUpdate(ctx); !st.Ready || f.count("/stable/halyard-desktop") != fetched {
		t.Fatalf("the finished download was not used: %+v", st)
	}
	os.WriteFile(filepath.Join(dir, "halyard.apk"), []byte("something else"), 0o600)
	again.phone, again.state.Ready = &Phone{Dir: dir, Install: again.phone.Install}, false
	if st := again.DownloadUpdate(ctx); !st.Ready || f.count("/stable/halyard-desktop") != fetched+1 {
		t.Fatalf("a changed file was kept: %+v", st)
	}
	svc.DiscardUpdate()
	if left(dir) != 0 || svc.InstallUpdate(ctx) == nil {
		t.Fatal("a discarded update stayed")
	}

	other, _, _ := ed25519.GenerateKey(rand.Reader)
	svc, installed, dir = phone(other, "", false)
	svc.CheckForUpdate(ctx)
	if st := svc.DownloadUpdate(ctx); st.Ready || st.Problem == "" || left(dir) != 0 || svc.InstallUpdate(ctx) == nil || len(*installed) != 0 {
		t.Fatalf("an update signed with another key got through: %+v", st)
	}

	svc, _, dir = phone(f.pub, "org.fdroid.fdroid", false)
	svc.CheckForUpdate(ctx)
	if st := svc.DownloadUpdate(ctx); st.Ready || st.Available != "1.1.0" || !strings.Contains(st.NotSelf, "F-Droid") || left(dir) != 0 {
		t.Fatalf("a store's copy: %+v", st)
	}
	if ok, why := PhoneEligibility("com.example.shop", true); ok || !strings.Contains(why, "com.example.shop") {
		t.Fatalf("an unknown store: %v %q", ok, why)
	}
}
