package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/update"
)

// build compiles halyard as a release would: a version and the update key.
func build(t *testing.T, out, ver, key string) {
	t.Helper()
	ld := "-X github.com/AnoRebel/halyard/core/pkg/version.Version=" + ver + " -X main.updateKey=" + key
	if b, err := exec.Command("go", "build", "-ldflags", ld, "-o", out, ".").CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", ver, err, b)
	}
}

func TestSelfUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two binaries")
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := base64.StdEncoding.EncodeToString(pub)
	dir := t.TempDir()
	installed := filepath.Join(dir, "install", "halyard")
	os.MkdirAll(filepath.Dir(installed), 0o755)
	build(t, installed, "1.0.0", key)
	newer := filepath.Join(dir, "halyard-1.1.0")
	build(t, newer, "1.1.0", key)
	art, _ := os.ReadFile(newer)

	var tampered, noActions, tamperLog, relabelled atomic.Bool
	a, _ := update.Sign(priv, bytes.NewReader(art))
	a.URL, a.Platform, a.Arch = "halyard-1.1.0", runtime.GOOS, runtime.GOARCH
	logs := map[bool][]byte{ // noActions → changelog
		false: []byte(`{"versions":[{"version":"1.1.0","actions":[{"type":"action","text":"Update your server first."}],"entries":[{"type":"added","text":"Drops."}]},{"version":"1.0.0","entries":[{"type":"added","text":"Old news."}]}]}`),
		true:  []byte(`{"versions":[{"version":"1.1.0","entries":[{"type":"fixed","text":"A quieter tray."}]}]}`),
	}
	sign := func(b []byte) update.Artifact {
		c, _ := update.Sign(priv, bytes.NewReader(b))
		c.URL = "changelog.json"
		return c
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stable/latest.json":
			m := update.Manifest{SchemaVersion: 1, Version: "1.1.0", Channel: "stable", Artifacts: []update.Artifact{a},
				Metadata: map[string]any{"changelog": sign(logs[noActions.Load()])}}
			if err := m.SignRelease(priv, update.CLI); err != nil {
				t.Error(err)
			}
			if relabelled.Load() {
				m.Version = "9.0.0"
			}
			json.NewEncoder(w).Encode(m)
		case "/stable/changelog.json":
			b := logs[noActions.Load()]
			if tamperLog.Load() {
				b = bytes.Replace(b, []byte("server"), []byte("router"), 1)
			}
			w.Write(b)
		case "/stable/halyard-1.1.0":
			b := art
			if tampered.Load() {
				b = append(bytes.Clone(art[:len(art)-1]), art[len(art)-1]^1)
			}
			w.Write(b)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	run := func(args ...string) (string, int) {
		c := exec.Command(installed, args...)
		c.Env = append(os.Environ(), "HALYARD_UPDATE_MANIFEST="+srv.URL+"/{{channel}}/latest.json", "NO_COLOR=1")
		out, _ := c.CombinedOutput()
		return string(out), c.ProcessState.ExitCode()
	}
	ver := func() string {
		out, _ := run("version", "--json")
		var v map[string]string
		json.Unmarshal([]byte(out), &v)
		return v["version"]
	}

	// Other commands mention it once a day, only in a terminal.
	if sh, err := exec.LookPath("script"); err == nil && runtime.GOOS == "linux" {
		state := t.TempDir()
		tty := func(env string, args ...string) string {
			c := exec.Command(sh, "-qec", installed+" "+strings.Join(args, " "), "/dev/null")
			for _, e := range os.Environ() {
				if !strings.HasPrefix(e, "CI=") && !strings.HasPrefix(e, "HALYARD_") {
					c.Env = append(c.Env, e)
				}
			}
			c.Env = append(c.Env, "HALYARD_UPDATE_MANIFEST="+srv.URL+"/{{channel}}/latest.json", "HALYARD_STATE="+state, "NO_COLOR=1", env)
			out, _ := c.CombinedOutput()
			return string(out)
		}
		const says = "halyard 1.1.0 is available (you have 1.0.0)."
		for _, quiet := range [][]string{{"HALYARD_NO_UPDATE_CHECK=1", "version"}, {"CI=true", "version"}, {"A=b", "version", "--json"}, {"A=b", "changelog"}} {
			if out := tty(quiet[0], quiet[1:]...); strings.Contains(out, says) {
				t.Fatalf("%q told about an update: %s", quiet, out)
			}
		}
		if out := tty("A=b", "version"); !strings.Contains(out, says) || !strings.Contains(out, "Update your server first.") || !strings.Contains(out, "Drops.") || strings.Contains(out, "Old news.") {
			t.Fatalf("no notice with a quick look at the changes: %s", out)
		}
		if out := tty("A=b", "version"); strings.Contains(out, says) {
			t.Fatalf("told twice in a day: %s", out)
		}
		os.Remove(filepath.Join(state, noticeStamp))
		tamperLog.Store(true)
		if out := tty("A=b", "version"); !strings.Contains(out, says) || strings.Contains(out, "router") {
			t.Fatalf("an unverified changelog: %s", out)
		}
		tamperLog.Store(false)
	}

	out, code := run("update", "--check", "--json")
	var r updateResult
	if json.Unmarshal([]byte(out), &r); code != 0 || r.Available != "1.1.0" || r.Updated || !r.SelfUpdate ||
		r.Changes == nil || len(r.Changes.Versions) != 1 || r.Changes.Versions[0].Actions[0].Text != "Update your server first." {
		t.Fatalf("check: %d %s", code, out)
	}
	if out, _ := run("update", "--check"); !strings.Contains(out, "Action required:") || strings.Contains(out, "Old news.") {
		t.Fatalf("check lists the range's changes, actions first: %s", out)
	}

	// Required actions: no terminal and no --yes → refused, listing them.
	if out, code := run("update"); code != 2 || !strings.Contains(out, "Update your server first.") || !strings.Contains(out, "--yes") {
		t.Fatalf("without --yes: %d %s", code, out)
	}
	if out, code := run("update", "--json"); code != 2 || strings.Count(out, `"available"`) != 1 {
		t.Fatalf("--json without --yes: one JSON object and exit 2: %d %s", code, out)
	}
	// A changelog that doesn't verify isn't shown, and also needs --yes.
	tamperLog.Store(true)
	if out, code := run("update"); code != 2 || strings.Contains(out, "router") || !strings.Contains(out, "couldn't be verified") {
		t.Fatalf("unverified changelog: %d %s", code, out)
	}
	tamperLog.Store(false)
	if ver() != "1.0.0" {
		t.Fatal("replaced without confirmation")
	}
	if ver() != "1.0.0" {
		t.Fatal("--check replaced the binary")
	}

	tampered.Store(true)
	if out, code := run("update", "--yes"); code == 0 || !strings.Contains(out, "not installed") {
		t.Fatalf("tampered release: %d %s", code, out)
	}
	if ver() != "1.0.0" {
		t.Fatal("a tampered release replaced the binary")
	}

	tampered.Store(false)
	// A file Halyard signed, offered as a version it isn't.
	relabelled.Store(true)
	if out, code := run("update", "--yes"); code == 0 || !strings.Contains(out, "not signed as this version") || ver() != "1.0.0" {
		t.Fatalf("relabelled release: %d %s", code, out)
	}
	relabelled.Store(false)
	noActions.Store(true) // nothing to confirm: installs without --yes
	if out, code := run("update"); code != 0 || !strings.Contains(out, "Updated halyard 1.0.0 → 1.1.0") {
		t.Fatalf("update: %d %s", code, out)
	}
	if got := ver(); got != "1.1.0" {
		t.Fatalf("version after update: %q", got)
	}
	if out, _ := run("update", "--check"); !strings.Contains(out, "is the newest stable release") {
		t.Fatalf("after update: %s", out)
	}
	if entries, _ := os.ReadDir(filepath.Dir(installed)); len(entries) != 1 {
		t.Fatalf("left files beside the binary: %v", entries)
	}
	if out, code := run("update", "--channel", "nightly"); code != 2 {
		t.Fatalf("bad channel: %d %s", code, out)
	}
}

func TestUpdateWithoutSource(t *testing.T) {
	stdout, stderr, code := runCLI(t, t.TempDir(), "update", "--check")
	if code == 0 || !strings.Contains(stdout+stderr, "can't update itself") {
		t.Fatalf("a dev build has no update source: %d %s %s", code, stdout, stderr)
	}
}
