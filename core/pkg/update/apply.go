package update

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/mod/semver"
)

// maxDownload caps a download with no size in its manifest.
const maxDownload = 512 << 20

// Newer reports whether available is a later version than current
// (semantic versions, with or without a leading "v").
func Newer(available, current string) bool {
	v := func(s string) string { return "v" + strings.TrimPrefix(s, "v") }
	a, c := v(available), v(current)
	return semver.IsValid(a) && (!semver.IsValid(c) || semver.Compare(a, c) > 0)
}

// Fetch reads the manifest at url. A missing manifest is an error, not
// "nothing new": a broken release URL must not look up to date.
func Fetch(ctx context.Context, client *http.Client, manifestURL string) (*Manifest, error) {
	resp, err := get(ctx, client, manifestURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return nil, fmt.Errorf("update: reading %s: %w", manifestURL, err)
	}
	if m.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("update: manifest schema %d, want %d", m.SchemaVersion, SchemaVersion)
	}
	return &m, nil
}

func get(ctx context.Context, client *http.Client, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("update: %s: %s", u, resp.Status)
	}
	return resp, nil
}

// SelfUpdatable says whether the binary at exe may replace itself, and if
// not, why: package-managed installs (updated by their package manager),
// HALYARD_NO_SELF_UPDATE=1, or a folder this user can't write.
func SelfUpdatable(exe string) (bool, string) {
	if managed, why := PackageManaged(exe); managed {
		return false, why
	}
	f, err := os.CreateTemp(filepath.Dir(exe), ".halyard-write-probe-*")
	if err != nil {
		return false, "can't write to " + filepath.Dir(exe)
	}
	f.Close()
	os.Remove(f.Name())
	return true, ""
}

// PackageManaged reports whether the copy at target (an executable, an
// AppImage or an .app bundle) belongs to a package manager, which then
// updates it: only copies people downloaded themselves update themselves.
// Packagers can also opt out with HALYARD_NO_SELF_UPDATE=1.
func PackageManaged(target string) (bool, string) {
	if os.Getenv("HALYARD_NO_SELF_UPDATE") == "1" {
		return true, "self-update is turned off (HALYARD_NO_SELF_UPDATE)"
	}
	p := strings.ToLower(strings.ReplaceAll(target, `\`, "/")) // Windows paths on any OS
	for _, m := range []string{
		"/usr/bin/", "/usr/sbin/", "/usr/lib/", "/usr/share/", "/opt/homebrew/", "/usr/local/cellar/",
		"/usr/local/caskroom/", "/home/linuxbrew/", "/nix/store/", "/snap/", "/var/lib/flatpak/",
		"/.local/share/flatpak/", "/scoop/apps/", "/winget/packages/", "/windowsapps/", "/chocolatey/lib/",
	} {
		if strings.Contains(p, m) {
			return true, "installed by a package manager (" + filepath.Dir(target) + "); update it there"
		}
	}
	// A Homebrew cask copies the .app into /Applications, so the cask's own
	// record is what tells.
	if strings.HasSuffix(p, ".app") {
		name := strings.TrimSuffix(filepath.Base(p), ".app")
		for _, room := range []string{"/opt/homebrew/Caskroom/", "/usr/local/Caskroom/"} {
			if _, err := os.Stat(room + name); err == nil {
				return true, "installed with Homebrew; update it with brew upgrade"
			}
		}
	}
	return false, ""
}

// Apply downloads artifact a (its URL relative to manifestURL), verifies it
// with the pinned key, and swaps it in for target. The download is staged
// beside target, so the swap is a rename on one filesystem; if anything
// fails, target is left as it was.
func Apply(ctx context.Context, client *http.Client, manifestURL string, a Artifact, pub ed25519.PublicKey, target string) error {
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	staged, err := Download(ctx, client, manifestURL, a, pub, filepath.Dir(target))
	if err != nil {
		return err
	}
	defer os.Remove(staged) // a no-op once renamed into place
	if err := os.Chmod(staged, info.Mode().Perm()); err != nil {
		return err
	}
	return swap(staged, target)
}

// Download fetches artifact a (its URL relative to manifestURL) into a new
// file in dir and verifies it with the pinned key. Nothing is left behind
// unless it verified; the file is then the caller's.
func Download(ctx context.Context, client *http.Client, manifestURL string, a Artifact, pub ed25519.PublicKey, dir string) (staged string, err error) {
	if a.Signature == "" {
		return "", ErrUnsigned // before downloading anything
	}
	base, err := url.Parse(manifestURL)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(a.URL)
	if err != nil {
		return "", err
	}
	resp, err := get(ctx, client, base.ResolveReference(ref).String())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	tmp, err := os.CreateTemp(dir, ".halyard-update-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	limit := int64(maxDownload)
	if a.Size > 0 {
		limit = a.Size + 1 // Verify rejects anything longer
	}
	_, err = io.Copy(tmp, io.LimitReader(resp.Body, limit))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	f, err := os.Open(tmp.Name())
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := Verify(pub, a, f); err != nil {
		return "", err
	}
	return tmp.Name(), nil
}

// swap puts staged in place of target. Unix renames over it atomically,
// even while it runs. Windows can't replace a running .exe, but can rename
// it: move it aside first, and back if the new one can't go in.
func swap(staged, target string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(staged, target)
	}
	old := target + ".old"
	os.Remove(old) // left by the previous update; in use only if that one still runs
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		if rerr := os.Rename(old, target); rerr != nil {
			return errors.Join(err, fmt.Errorf("restoring %s: %w", target, rerr))
		}
		return err
	}
	return nil
}
