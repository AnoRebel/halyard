package updater

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	wails "github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

// Phone is how Android updates the app. An app can't replace itself there:
// it hands the new version to Android's installer, which asks the user and
// accepts it only if it is signed with the same key as the installed one.
type Phone struct {
	Dir     string                                           // for the download only; kept between runs
	Source  func() (installer string, store bool, err error) // who installed this copy
	Install func(path string) error                          // shows Android's installer
}

// UsePhone makes s update the way p does. Call it before Use. A function
// for the same reason as Use.
func UsePhone(s *Service, p Phone) {
	s.phone = &p
	s.Eligibility = func() (bool, string) {
		by, store, err := p.Source()
		if err != nil {
			return false, "Android doesn't say where Halyard was installed from: " + err.Error()
		}
		return PhoneEligibility(by, store)
	}
}

// stores are the apps that keep what they installed up to date themselves.
// From Android 13 a store also says it is one.
var stores = map[string]string{
	"com.android.vending":         "Google Play",
	"org.fdroid.fdroid":           "F-Droid",
	"org.fdroid.basic":            "F-Droid Basic",
	"com.looker.droidify":         "Droid-ify",
	"com.machiav3.neostore":       "Neo Store",
	"com.aurora.store":            "Aurora Store",
	"dev.imranr.obtainium":        "Obtainium",
	"dev.imranr.obtainium.fdroid": "Obtainium",
	"zed.rainxch.githubstore":     "Komi Store",
}

// PhoneEligibility reports whether a copy that the app named installer put
// on the phone updates itself. Copies from a store don't: the store does it.
func PhoneEligibility(installer string, store bool) (bool, string) {
	name := stores[installer]
	if name == "" && store {
		name = installer
	}
	if name != "" {
		return false, "installed with " + name + ", which updates it"
	}
	return true, ""
}

// downloadAPK fetches and verifies the channel's newest release. Wails'
// updater can't: it downloads beside the running program, which is a
// system folder on Android.
func (s *Service) downloadAPK(ctx context.Context) error {
	s.dl.Lock() // the background check may be downloading already
	defer s.dl.Unlock()
	st := s.UpdateState()
	if st.Ready {
		return nil
	}
	if st.Available == "" {
		return wails.ErrNoPendingRelease
	}
	u := s.channelURL()
	m, err := update.Fetch(ctx, s.client, u)
	if err != nil {
		return err
	}
	a, ok := m.Pick(runtime.GOOS, runtime.GOARCH)
	if !ok || !update.Newer(m.Version, st.Current) {
		return wails.ErrNoPendingRelease
	}
	if err := m.VerifyRelease(s.publicKey, update.Desktop, s.store.Settings().Channel, runtime.GOOS+"/"+runtime.GOARCH, a); err != nil {
		return err
	}
	if err := os.MkdirAll(s.phone.Dir, 0o700); err != nil {
		return err
	}
	// Android can end the app when the user lets it install apps, so a
	// download from before that is still good. Anything else there is old.
	apk := filepath.Join(s.phone.Dir, "halyard.apk")
	if !s.verified(apk, a) {
		old, _ := os.ReadDir(s.phone.Dir)
		for _, f := range old {
			os.Remove(filepath.Join(s.phone.Dir, f.Name()))
		}
		path, err := update.Download(ctx, s.client, u, a, s.publicKey, s.phone.Dir)
		if err != nil {
			return err
		}
		if err := os.Rename(path, apk); err != nil {
			os.Remove(path)
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apk, s.state.Available = apk, m.Version
	return nil
}

func (s *Service) verified(path string, a update.Artifact) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	return update.Verify(s.publicKey, a, f) == nil
}

func (s *Service) installAPK() error {
	s.mu.Lock()
	apk := s.apk
	s.mu.Unlock()
	if apk == "" {
		return errors.New("download the update first")
	}
	return s.phone.Install(apk)
}
