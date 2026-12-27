package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	wails "github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/endpoint"

	"github.com/AnoRebel/halyard/core/pkg/changelog"
	"github.com/AnoRebel/halyard/core/pkg/update"
)

// State is what the window shows about updates.
type State struct {
	Enabled    bool   `json:"enabled"`    // this build has an update source and key
	SelfUpdate bool   `json:"selfUpdate"` // this copy can replace itself
	NotSelf    string `json:"notSelf,omitempty"`
	ReleaseURL string `json:"releaseUrl,omitempty"` // where to download by hand
	Current    string `json:"current"`
	Available  string `json:"available,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Ready      bool   `json:"ready"` // downloaded and verified
	Checking   bool   `json:"checking"`
	Checked    bool   `json:"checked"` // a check succeeded since the app started
	Problem    string `json:"problem,omitempty"`
}

// Service checks, downloads, installs and discards updates with the Wails
// updater. Checking says what exists, downloading prepares it, installing
// happens only when the user says so.
type Service struct {
	manifestURL string // may contain {{channel}}
	publicKey   []byte
	store       *Store
	client      *http.Client
	// Eligibility says whether this copy can replace itself (a field for tests).
	Eligibility func() (bool, string)

	mu    sync.Mutex
	w     *wails.Updater
	state State

	phone *Phone // set on Android only
	dl    sync.Mutex
	apk   string // the verified download there
}

// NewService builds the updater for the version running now. manifestURL
// and publicKey are built into the app: whoever can change a release still
// can't sign one. Without them, updates are off in this build.
func NewService(manifestURL string, publicKey []byte, current, releaseURL, settingsPath string) *Service {
	return &Service{manifestURL: manifestURL, publicKey: publicKey, store: OpenStore(settingsPath),
		client: httpClient(), Eligibility: CanSelfUpdate, state: State{Current: current, ReleaseURL: releaseURL}}
}

// Use hands the app's Wails updater to s once the app exists. A function,
// not a method: Wails would bind a method for the window to call.
func Use(s *Service, w *wails.Updater) error {
	if s.manifestURL == "" || len(s.publicKey) == 0 {
		return errors.New("this build has no update source")
	}
	if err := w.Init(wails.Config{CurrentVersion: s.state.Current, Providers: []wails.Provider{&channelSource{s}},
		PublicKey: s.publicKey, Window: wails.WindowNone}); err != nil {
		return err
	}
	self, why := s.Eligibility()
	s.mu.Lock()
	s.w = w
	s.state.Enabled = true
	s.state.SelfUpdate, s.state.NotSelf = self, why
	s.mu.Unlock()
	return nil
}

// channelSource reads the manifest of the channel chosen at check time, so
// switching channels needs no restart.
type channelSource struct{ s *Service }

func (c *channelSource) Name() string { return "endpoint" }

func (c *channelSource) provider() (*endpoint.Provider, error) {
	ch := c.s.store.Settings().Channel
	return endpoint.New(endpoint.Config{URL: c.s.channelURL(), Channel: ch, HTTPClient: c.s.client})
}

func (s *Service) channelURL() string {
	return strings.ReplaceAll(s.manifestURL, "{{channel}}", s.store.Settings().Channel)
}

// Changes is the newest release's changelog, shown before installing.
// Changelog is set only when it verified with the built-in key: its
// required actions tell people what to do, so an unverified one is never
// shown; Problem says why.
type Changes struct {
	Verified  bool                 `json:"verified"`
	Changelog *changelog.Changelog `json:"changelog,omitempty"`
	Problem   string               `json:"problem,omitempty"`
}

// UpdateChanges fetches and verifies the channel's release changelog.
func (s *Service) UpdateChanges(ctx context.Context) Changes {
	s.mu.Lock()
	enabled := s.w != nil
	s.mu.Unlock()
	if !enabled {
		return Changes{Problem: "this build has no update source"}
	}
	u := s.channelURL()
	m, err := update.Fetch(ctx, s.client, u)
	if err != nil {
		return Changes{Problem: err.Error()}
	}
	c, err := update.FetchChangelog(ctx, s.client, u, m, s.publicKey, update.Desktop, s.store.Settings().Channel)
	if err != nil {
		return Changes{Problem: err.Error()}
	}
	return Changes{Verified: true, Changelog: c}
}

func (c *channelSource) Check(ctx context.Context, req wails.CheckRequest) (*wails.Release, error) {
	p, err := c.provider()
	if err != nil {
		return nil, err
	}
	ch := c.s.store.Settings().Channel
	rel, err := p.Check(ctx, req)
	if err != nil || rel == nil {
		return rel, err
	}
	// Wails verifies the file; this verifies that it is the version offered.
	if rel.Verification == nil {
		return nil, update.ErrUnsigned
	}
	if err := update.VerifyRelease(c.s.publicKey, update.Desktop, rel.Version, ch, runtime.GOOS+"/"+runtime.GOARCH,
		rel.Verification.Digest, rel.Metadata); err != nil {
		return nil, err
	}
	return rel, nil
}

func (c *channelSource) Download(ctx context.Context, r *wails.Release, dst io.Writer, progress func(int64, int64)) error {
	p, err := c.provider()
	if err != nil {
		return err
	}
	return p.Download(ctx, r, dst, progress)
}

// httpClient bounds connecting and waiting for headers, not the whole
// download. A missing manifest is an error, not "up to date": a broken
// release URL must not look like there is never anything new.
func httpClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 30 * time.Second}).DialContext
	t.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: notFoundIsError{t}}
}

type notFoundIsError struct{ base http.RoundTripper }

func (t notFoundIsError) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(r)
	if err == nil && resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: not found", r.URL)
	}
	return resp, err
}

// UpdateState reports what the window should show.
func (s *Service) UpdateState() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// UpdateSettings returns when and where this looks for updates.
func (s *Service) UpdateSettings() Settings { return s.store.Settings() }

// SetUpdateSettings records a change; a new channel forgets what the old
// one offered.
func (s *Service) SetUpdateSettings(n Settings) error {
	old := s.store.Settings()
	if err := s.store.Save(n); err != nil {
		return err
	}
	if n.Channel != old.Channel {
		s.mu.Lock()
		s.state.Available, s.state.Notes, s.state.Problem = "", "", ""
		s.state.Checked = false // the new channel hasn't been asked yet
		s.mu.Unlock()
		s.DiscardUpdate() // and Ready
	}
	return nil
}

func (s *Service) fail(msg string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Problem = msg
	return s.state
}

// CheckForUpdate asks the channel's manifest for a newer release. Failures
// come back in State.Problem: an unreachable server is news, not a crash.
// The user asked and sees the answer, so it isn't announced again.
func (s *Service) CheckForUpdate(ctx context.Context) State {
	st := s.check(ctx)
	if st.Available != "" {
		s.store.MarkAnnounced(st.Available)
	}
	return st
}

func (s *Service) check(ctx context.Context) State {
	s.mu.Lock()
	w := s.w
	s.mu.Unlock()
	if w == nil {
		return s.fail("This build can't check for updates; download new versions from the release page.")
	}
	if s.store.Settings().Every == Off {
		return s.fail("Updates are off. Choose another setting to check.")
	}
	s.mu.Lock()
	s.state.Checking, s.state.Problem = true, ""
	s.mu.Unlock()

	rel, err := w.Check(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Checking = false
	if err != nil {
		s.state.Problem = err.Error()
		return s.state
	}
	s.store.MarkChecked(time.Now())
	s.state.Checked = true
	if rel == nil {
		s.state.Available, s.state.Notes, s.state.Ready = "", "", false
		return s.state
	}
	if rel.Version != s.state.Available {
		s.state.Ready = false // a newer release than the one downloaded
	}
	s.state.Available, s.state.Notes = rel.Version, rel.Notes
	return s.state
}

// installable is the updater if this copy can replace itself: there is no
// point downloading what can't be installed.
func (s *Service) installable() (*wails.Updater, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.w == nil:
		return nil, "This build can't update itself; download new versions from the release page."
	case !s.state.SelfUpdate:
		return nil, "This copy can't update itself (" + s.state.NotSelf + "); download the new version from the release page."
	}
	return s.w, ""
}

// DownloadUpdate fetches the release the last check found and verifies it
// (signature with the built-in key, then digest) before keeping it.
func (s *Service) DownloadUpdate(ctx context.Context) State {
	w, why := s.installable()
	if w == nil {
		return s.fail(why)
	}
	var err error
	if s.phone != nil {
		err = s.downloadAPK(ctx)
	} else {
		err = w.DownloadAndInstall(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case errors.Is(err, wails.ErrNoPendingRelease):
		s.state.Problem = "There is nothing to download; check for an update first."
	case err != nil:
		s.state.Problem, s.state.Ready = err.Error(), false
	default:
		s.state.Problem, s.state.Ready = "", true
	}
	return s.state
}

// InstallUpdate quits and lets Wails' helper swap in the downloaded update
// and start it (rolling back if it won't start).
func (s *Service) InstallUpdate(ctx context.Context) error {
	w, why := s.installable()
	if w == nil {
		return errors.New(why)
	}
	if !s.UpdateState().Ready {
		return errors.New("download the update first")
	}
	if s.phone != nil {
		return s.installAPK()
	}
	return w.Restart(ctx)
}

// DiscardUpdate deletes a downloaded update; the running version carries on.
func (s *Service) DiscardUpdate() {
	s.mu.Lock()
	w, apk := s.w, s.apk
	s.state.Ready, s.apk = false, ""
	s.mu.Unlock()
	if apk != "" {
		os.Remove(apk)
	}
	if w != nil {
		if dir := stagingDir(w.DownloadedPath()); dir != "" {
			os.RemoveAll(dir)
		}
	}
}

// stagingDir is the "wails-update-*" folder a downloaded update sits in.
func stagingDir(p string) string {
	for p != "" && p != filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), "wails-update-") {
			return p
		}
		p = filepath.Dir(p)
	}
	return ""
}

// Start runs s's background checks as the settings ask until ctx ends:
// waking hourly (a day-long timer doesn't survive a sleeping laptop) and
// checking when due. The first look waits a little after launch. A
// function for the same reason as Use. found tells the user about a new
// version, once each; false (Do not disturb) tries again at the next wake.
func Start(ctx context.Context, s *Service, firstDelay time.Duration, found func(Found) bool) {
	go func() {
		// Known before a restart: look again now, so the window keeps offering it.
		st := s.store.Settings()
		_, auto := st.Every.every()
		again := auto && update.Newer(st.Announced, s.UpdateState().Current)
		wait := firstDelay
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = time.Hour
			if st := s.store.Settings(); st.Due(time.Now()) || again {
				again = false
				if s.check(ctx).Available != "" && st.Download {
					s.DownloadUpdate(ctx)
				}
			}
			s.announce(ctx, found)
		}
	}()
}

// Found is a new version to tell the user about.
type Found struct {
	Version string
	Body    string // a line on what's new, from the verified changelog
}

func (s *Service) announce(ctx context.Context, found func(Found) bool) {
	st, state := s.store.Settings(), s.UpdateState()
	_, auto := st.Every.every()
	if !auto || state.Available == "" || state.Available == st.Announced {
		return
	}
	if s.phone != nil && !state.SelfUpdate {
		return // the app store there tells the user, once it has the version
	}
	f := Found{Version: state.Available, Body: "Open Halyard to see what's new."}
	if c := s.UpdateChanges(ctx); c.Verified {
		if line := headline(*c.Changelog, state.Current, state.Available); line != "" {
			f.Body = line
		}
	}
	if found(f) {
		s.store.MarkAnnounced(f.Version)
	}
}

// headline is the first change that matters to this app, and how many more
// there are.
func headline(c changelog.Changelog, current, next string) string {
	r, err := c.Filter(changelog.Query{Since: current, Until: next, Components: []string{"desktop", "core"}})
	if err != nil {
		return ""
	}
	first, n := "", 0
	for _, v := range r.Versions {
		for _, e := range v.Entries {
			if n++; n == 1 {
				first = strings.NewReplacer("**", "", "__", "", "`", "").Replace(e.Text)
			}
		}
	}
	if rs := []rune(first); len(rs) > 120 {
		first = strings.TrimSpace(string(rs[:119])) + "…"
	}
	switch n {
	case 0, 1:
		return first
	case 2:
		return first + "\nAnd 1 more change."
	}
	return fmt.Sprintf("%s\nAnd %d more changes.", first, n-1)
}
