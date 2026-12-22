package changelog

import (
	"fmt"
	"strconv"
	"strings"
)

// Next works out the version that releases the Unreleased entries.
//
// bump is "auto", "patch", "minor" or "major". Auto reads the entries since
// the last stable release (Unreleased and any betas after it): Action
// required, Removed or Deprecated is a breaking change (major, or minor
// while the major version is 0); Added or Changed is minor; anything else is
// a patch. beta makes it the next "-beta.N" of that version.
func (c Changelog) Next(bump string, beta bool) (string, error) {
	base := "0.0.0"
	for _, v := range c.Versions {
		if v.Version != "Unreleased" && !strings.Contains(v.Version, "-") && Compare(v.Version, base) > 0 {
			base = v.Version
		}
	}
	var pending []Entry
	unreleased := false
	for _, v := range c.Versions {
		if v.Version == "Unreleased" {
			unreleased = len(v.Actions)+len(v.Entries) > 0
		}
		if Compare(v.Version, base) > 0 {
			pending = append(append(pending, v.Actions...), v.Entries...)
		}
	}
	if !unreleased {
		return "", fmt.Errorf("nothing to release: Unreleased has no entries")
	}
	n := [3]int{}
	for i, p := range strings.SplitN(base, ".", 3) {
		n[i], _ = strconv.Atoi(p)
	}
	if bump == "auto" {
		bump = "patch"
		for _, e := range pending {
			switch e.Type {
			case "action", "removed", "deprecated":
				bump = "major"
			case "added", "changed":
				if bump == "patch" {
					bump = "minor"
				}
			}
		}
		if bump == "major" && n[0] == 0 {
			bump = "minor"
		}
	}
	switch bump {
	case "major":
		n = [3]int{n[0] + 1, 0, 0}
	case "minor":
		n = [3]int{n[0], n[1] + 1, 0}
	case "patch":
		n[2]++
	default:
		return "", fmt.Errorf("bump must be auto, patch, minor or major, not %q", bump)
	}
	next := fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2])
	if !beta {
		return next, nil
	}
	b := 0
	for _, v := range c.Versions {
		if k, ok := strings.CutPrefix(v.Version, next+"-beta."); ok {
			if i, err := strconv.Atoi(k); err == nil && i > b {
				b = i
			}
		}
	}
	return fmt.Sprintf("%s-beta.%d", next, b+1), nil
}

// Release turns the Unreleased heading in src into "## [version] - date"
// under a new, empty Unreleased.
func Release(src, version, date string) (string, error) {
	const h = "## [Unreleased]\n"
	if strings.Count(src, h) != 1 {
		return "", fmt.Errorf("CHANGELOG.md needs exactly one %q line", strings.TrimSpace(h))
	}
	out := strings.Replace(src, h, h+"\n## ["+version+"] - "+date+"\n", 1)
	if _, err := Parse(out); err != nil {
		return "", err
	}
	return out, nil
}
