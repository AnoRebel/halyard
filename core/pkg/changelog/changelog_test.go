package changelog

import (
	"bytes"
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite changelog.json from CHANGELOG.md")

const sample = `# Changelog

Intro text.

## [Unreleased]

### Action required

- (desktop) Re-pair your phone:
  the pairing format changed.

### Added

- (cli) First.
- Untagged second.

## [1.2.0-rc.1] - 2026-12-01

### Changed

- (server) Changed one.

### Deprecated

- (web) Old thing.

### Removed

- (core) Gone.

### Fixed

- Fixed one.

### Security

- (server) Patched.

[1.2.0-rc.1]: https://example.com/releases/1.2.0-rc.1
`

func TestParse(t *testing.T) {
	c, err := Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Versions) != 2 || c.Versions[0].Version != "Unreleased" || c.Versions[1].Version != "1.2.0-rc.1" || c.Versions[1].Date != "2026-12-01" {
		t.Fatalf("%+v", c.Versions)
	}
	u := c.Versions[0]
	if len(u.Actions) != 1 || u.Actions[0] != (Entry{"action", "desktop", "Re-pair your phone: the pairing format changed."}) {
		t.Fatalf("actions %+v", u.Actions)
	}
	if len(u.Entries) != 2 || u.Entries[0] != (Entry{"added", "cli", "First."}) || u.Entries[1] != (Entry{"added", "", "Untagged second."}) {
		t.Fatalf("entries in order %+v", u.Entries)
	}
	var types []string
	for _, e := range c.Versions[1].Entries {
		types = append(types, e.Type+"/"+e.Component)
	}
	if got := strings.Join(types, " "); got != "changed/server deprecated/web removed/core fixed/ security/server" {
		t.Fatal("every section, in order:", got)
	}
}

func TestParseErrors(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"heading":          {"## 1.0.0\n", ":1: version heading"},
		"no date":          {"## [1.0.0]\n", "needs a date"},
		"bad semver":       {"## [1.0] - 2026-01-01\n", ":1: version heading"},
		"unknown section":  {"## [Unreleased]\n\n### Improved\n", ":3: unknown section"},
		"action not first": {"## [Unreleased]\n### Added\n- a\n### Action required\n- b\n", ":4: \"Action required\" must come first"},
		"twice":            {"## [Unreleased]\n### Added\n- a\n### Added\n", ":4: section \"Added\" appears twice"},
		"bad tag":          {"## [Unreleased]\n### Added\n- (docs) a\n", ":3: component tag"},
		"outside section":  {"## [Unreleased]\n- a\n", ":2: entry outside"},
		"stray text":       {"## [Unreleased]\n### Added\nprose\n", ":3: expected"},
		"empty":            {"# Changelog\n", "no versions"},
	} {
		if _, err := Parse(tc.src); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
}

// TestRepositoryChangelog checks CHANGELOG.md and that changelog.json is
// generated from it. To regenerate:
//
//	go test ./pkg/changelog -run TestRepositoryChangelog -update
func TestRepositoryChangelog(t *testing.T) {
	src, err := os.ReadFile("../../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(string(src))
	if err != nil {
		t.Fatal(err)
	}
	want := c.JSON()
	if *update {
		if err := os.WriteFile("changelog.json", want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile("changelog.json"); !bytes.Equal(got, want) {
		t.Fatal("changelog.json is stale; run: go test ./pkg/changelog -run TestRepositoryChangelog -update")
	}
	if len(Embedded().Versions) != len(c.Versions) {
		t.Fatal("embedded changelog differs")
	}
}
