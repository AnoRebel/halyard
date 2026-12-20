// Package changelog reads CHANGELOG.md (Keep a Changelog 1.1.0, SemVer, an
// optional "Action required" section first, optional component tags) into
// the data every app shows. The repository's changelog is embedded as
// changelog.json, regenerated and checked by this package's tests.
package changelog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Section types, in the order a version lists them.
var sections = map[string]string{
	"Action required": "action",
	"Added":           "added",
	"Changed":         "changed",
	"Deprecated":      "deprecated",
	"Removed":         "removed",
	"Fixed":           "fixed",
	"Security":        "security",
}

// Components an entry may name with a leading "(tag)".
var components = map[string]bool{"cli": true, "desktop": true, "web": true, "server": true, "core": true}

// Entry is one change.
type Entry struct {
	Type      string `json:"type"`                // added, changed, …; "action" for required actions
	Component string `json:"component,omitempty"` // cli, desktop, web, server, core
	Text      string `json:"text"`                // Markdown inline text
}

// Version is one release (or "Unreleased").
type Version struct {
	Version string  `json:"version"`
	Date    string  `json:"date,omitempty"`    // YYYY-MM-DD; "" for Unreleased
	Actions []Entry `json:"actions,omitempty"` // steps users must take, shown first
	Entries []Entry `json:"entries"`
}

// Changelog is the whole history, newest first as written.
type Changelog struct {
	Versions []Version `json:"versions"`
}

var (
	versionRe = regexp.MustCompile(`^## \[(Unreleased|(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?)\](?: - (\d{4}-\d{2}-\d{2}))?$`)
	tagRe     = regexp.MustCompile(`^\(([a-z]+)\)\s+`)
	linkRe    = regexp.MustCompile(`^\[[^\]]+\]: \S+$`)
)

// Parse reads a changelog; errors name the line.
func Parse(src string) (Changelog, error) {
	var c Changelog
	var v *Version
	var section string
	var last *Entry
	seen := map[string]bool{}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	fail := func(i int, format string, a ...any) (Changelog, error) {
		return Changelog{}, fmt.Errorf("CHANGELOG.md:%d: %s", i+1, fmt.Sprintf(format, a...))
	}
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "## "):
			m := versionRe.FindStringSubmatch(line)
			if m == nil {
				return fail(i, "version heading must be \"## [Unreleased]\" or \"## [X.Y.Z] - YYYY-MM-DD\", got %q", line)
			}
			if m[1] != "Unreleased" && m[7] == "" {
				return fail(i, "version %s needs a date: \"## [%s] - YYYY-MM-DD\"", m[1], m[1])
			}
			if m[1] == "Unreleased" && m[7] != "" {
				return fail(i, "Unreleased has no date")
			}
			c.Versions = append(c.Versions, Version{Version: m[1], Date: m[7], Entries: []Entry{}})
			v, section, last = &c.Versions[len(c.Versions)-1], "", nil
			seen = map[string]bool{}
		case strings.HasPrefix(line, "### "):
			name := strings.TrimPrefix(line, "### ")
			t, ok := sections[name]
			switch {
			case v == nil:
				return fail(i, "section %q before any version heading", name)
			case !ok:
				return fail(i, "unknown section %q (use Action required, Added, Changed, Deprecated, Removed, Fixed, or Security)", name)
			case seen[t]:
				return fail(i, "section %q appears twice in %s", name, v.Version)
			case t == "action" && len(seen) > 0:
				return fail(i, "\"Action required\" must come first in %s", v.Version)
			}
			seen[t], section, last = true, t, nil
		case strings.HasPrefix(line, "- "):
			if section == "" {
				return fail(i, "entry outside a \"### Section\"")
			}
			text := strings.TrimSpace(strings.TrimPrefix(line, "- "))
			e := Entry{Type: section}
			if strings.HasPrefix(text, "(") {
				m := tagRe.FindStringSubmatch(text)
				if m == nil || !components[m[1]] {
					return fail(i, "component tag must be one of (cli), (desktop), (web), (server), (core)")
				}
				e.Component, text = m[1], text[len(m[0]):]
			}
			if text == "" {
				return fail(i, "empty entry")
			}
			e.Text = text
			if section == "action" {
				v.Actions = append(v.Actions, e)
				last = &v.Actions[len(v.Actions)-1]
			} else {
				v.Entries = append(v.Entries, e)
				last = &v.Entries[len(v.Entries)-1]
			}
		case strings.HasPrefix(line, "  ") && strings.TrimSpace(line) != "" && last != nil:
			last.Text += " " + strings.TrimSpace(line) // continuation
		case strings.TrimSpace(line) == "" || linkRe.MatchString(line):
			if strings.TrimSpace(line) == "" {
				last = nil
			}
		case v == nil:
			// title and preamble
		default:
			return fail(i, "expected \"- entry\", \"### Section\", or a version heading, got %q", line)
		}
	}
	if len(c.Versions) == 0 {
		return Changelog{}, fmt.Errorf("CHANGELOG.md: no versions")
	}
	return c, nil
}

// JSON is the changelog.json form.
func (c Changelog) JSON() []byte {
	b, _ := json.MarshalIndent(c, "", "  ")
	return append(b, '\n')
}

//go:embed changelog.json
var embedded []byte

// Embedded returns the changelog this build was made with.
func Embedded() Changelog {
	var c Changelog
	json.Unmarshal(embedded, &c)
	return c
}
