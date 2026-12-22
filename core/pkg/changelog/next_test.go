package changelog

import (
	"strings"
	"testing"
)

func TestNext(t *testing.T) {
	const head = "# Changelog\n\n## [Unreleased]\n\n"
	for _, tc := range []struct {
		name, src, bump string
		beta            bool
		want            string
	}{
		{"first release", head + "### Added\n\n- a\n", "auto", false, "0.1.0"},
		{"fix only", head + "### Fixed\n\n- f\n\n## [0.1.0] - 2026-01-01\n\n### Added\n\n- a\n", "auto", false, "0.1.1"},
		{"added", head + "### Added\n\n- a\n\n## [0.1.1] - 2026-01-01\n", "auto", false, "0.2.0"},
		{"breaking on 0.x is minor", head + "### Action required\n\n- do\n\n## [0.3.0] - 2026-01-01\n", "auto", false, "0.4.0"},
		{"breaking after 1.0", head + "### Removed\n\n- r\n\n## [1.2.3] - 2026-01-01\n", "auto", false, "2.0.0"},
		{"forced", head + "### Fixed\n\n- f\n\n## [1.2.3] - 2026-01-01\n", "major", false, "2.0.0"},
		{"beta", head + "### Added\n\n- a\n\n## [0.1.0] - 2026-01-01\n", "auto", true, "0.2.0-beta.1"},
		{"second beta", head + "### Fixed\n\n- f\n\n## [0.2.0-beta.1] - 2026-01-02\n\n### Added\n\n- a\n\n## [0.1.0] - 2026-01-01\n", "auto", true, "0.2.0-beta.2"},
		// The beta's Added still counts: a fix after it doesn't shrink 0.2.0 to 0.1.1.
		{"release after beta", head + "### Fixed\n\n- f\n\n## [0.2.0-beta.1] - 2026-01-02\n\n### Added\n\n- a\n\n## [0.1.0] - 2026-01-01\n", "auto", false, "0.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Parse(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Next(tc.bump, tc.beta)
			if err != nil || got != tc.want {
				t.Fatalf("Next = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	c, _ := Parse(head + "## [0.1.0] - 2026-01-01\n\n### Added\n\n- a\n")
	if _, err := c.Next("auto", false); err == nil {
		t.Fatal("an empty Unreleased released something")
	}
}

func TestRelease(t *testing.T) {
	src := "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- a\n"
	out, err := Release(src, "0.1.0", "2026-12-22")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "## [Unreleased]\n\n## [0.1.0] - 2026-12-22\n\n### Added\n\n- a\n") {
		t.Fatalf("got:\n%s", out)
	}
	c, _ := Parse(out)
	if len(c.Versions) != 2 || len(c.Versions[0].Entries) != 0 || len(c.Versions[1].Entries) != 1 {
		t.Fatalf("parsed: %+v", c.Versions)
	}
}
