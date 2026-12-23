package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/changelog"
)

// Each filter reaches the changelog query, the JSON form parses, and bad
// values are usage errors. The filters themselves are tested in
// pkg/changelog.
func TestChangelogCommand(t *testing.T) {
	st := t.TempDir()
	parse := func(args ...string) changelog.Changelog {
		t.Helper()
		out, errOut, code := runCLI(t, st, append([]string{"changelog", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("%v: code %d: %s", args, code, errOut)
		}
		var c changelog.Changelog
		if err := json.Unmarshal([]byte(out), &c); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return c
	}
	all := parse()
	// Newest first: Unreleased while it has entries, otherwise the latest release.
	if len(all.Versions) == 0 {
		t.Fatal("no versions")
	}
	for i := 1; i < len(all.Versions); i++ {
		if changelog.Compare(all.Versions[i-1].Version, all.Versions[i].Version) <= 0 {
			t.Fatalf("not newest first: %s before %s", all.Versions[i-1].Version, all.Versions[i].Version)
		}
	}
	each := func(c changelog.Changelog, ok func(changelog.Version, changelog.Entry) bool) bool {
		n := 0
		for _, v := range c.Versions {
			for _, e := range append(v.Actions, v.Entries...) {
				if !ok(v, e) {
					return false
				}
				n++
			}
		}
		return n > 0
	}
	if c := parse("--component", "server"); !each(c, func(_ changelog.Version, e changelog.Entry) bool { return e.Component == "server" }) {
		t.Fatal("--component")
	}
	if c := parse("--type", "added"); !each(c, func(_ changelog.Version, e changelog.Entry) bool { return e.Type == "added" }) {
		t.Fatal("--type")
	}
	if c := parse("--search", "RELAY"); !each(c, func(_ changelog.Version, e changelog.Entry) bool {
		return strings.Contains(strings.ToLower(e.Text), "relay")
	}) {
		t.Fatal("--search")
	}
	if c := parse("--until", "0.0.1"); len(c.Versions) != 0 { // every version is newer
		t.Fatal("--until", c.Versions)
	}
	if c := parse("--since", "0.0.1"); len(c.Versions) != len(all.Versions) {
		t.Fatal("--since")
	}
	if c := parse("--actions"); func() bool {
		for _, v := range c.Versions {
			if len(v.Entries) > 0 {
				return true
			}
		}
		return false
	}() {
		t.Fatal("--actions returned non-action entries")
	}
	if out, _, code := runCLI(t, st, "changelog", "--component", "cli"); code != 0 || !strings.Contains(out, "Added:") || !strings.Contains(out, "(cli)") {
		t.Fatalf("human output: %d\n%s", code, out)
	}
	for _, bad := range [][]string{{"--type", "improved"}, {"--component", "docs"}, {"--since", "latest"}} {
		if _, _, code := runCLI(t, st, append([]string{"changelog"}, bad...)...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
}
