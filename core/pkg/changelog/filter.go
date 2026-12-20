package changelog

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Query selects part of a changelog. Zero values select everything.
type Query struct {
	Since       string   // versions newer than this one
	Until       string   // versions up to and including this one
	Types       []string // added, changed, deprecated, removed, fixed, security, action
	Components  []string // cli, desktop, web, server, core
	Search      string   // case-insensitive text in an entry
	ActionsOnly bool     // only versions' required actions
}

// Filter returns the versions and entries q selects, in the same order;
// versions left empty are dropped.
func (c Changelog) Filter(q Query) (Changelog, error) {
	for _, t := range q.Types {
		known := false
		for _, s := range sections {
			known = known || s == t
		}
		if !known {
			return Changelog{}, fmt.Errorf("unknown type %q (added, changed, deprecated, removed, fixed, security, action)", t)
		}
	}
	for _, k := range q.Components {
		if !components[k] {
			return Changelog{}, fmt.Errorf("unknown component %q (cli, desktop, web, server, core)", k)
		}
	}
	for _, v := range []string{q.Since, q.Until} {
		if v != "" && !validVersion(v) {
			return Changelog{}, fmt.Errorf("%q is not a version (like 1.2.0) or Unreleased", v)
		}
	}
	search := strings.ToLower(q.Search)
	keep := func(e Entry) bool {
		return (len(q.Types) == 0 || slices.Contains(q.Types, e.Type)) &&
			(len(q.Components) == 0 || slices.Contains(q.Components, e.Component)) &&
			(search == "" || strings.Contains(strings.ToLower(e.Text), search))
	}
	out := Changelog{Versions: []Version{}}
	for _, v := range c.Versions {
		if q.Since != "" && Compare(v.Version, q.Since) <= 0 || q.Until != "" && Compare(v.Version, q.Until) > 0 {
			continue
		}
		f := Version{Version: v.Version, Date: v.Date, Entries: []Entry{}}
		for _, e := range v.Actions {
			if keep(e) {
				f.Actions = append(f.Actions, e)
			}
		}
		if !q.ActionsOnly {
			for _, e := range v.Entries {
				if keep(e) {
					f.Entries = append(f.Entries, e)
				}
			}
		}
		if len(f.Actions) > 0 || len(f.Entries) > 0 {
			out.Versions = append(out.Versions, f)
		}
	}
	return out, nil
}

func validVersion(v string) bool {
	return v == "Unreleased" || versionRe.MatchString("## ["+v+"]")
}

// Compare orders versions by SemVer precedence, Unreleased last (newest):
// -1, 0, or 1.
func Compare(a, b string) int {
	switch {
	case a == b:
		return 0
	case a == "Unreleased":
		return 1
	case b == "Unreleased":
		return -1
	}
	core := func(v string) (nums [3]int, pre string) {
		v, _, _ = strings.Cut(v, "+")
		v, pre, _ = strings.Cut(v, "-")
		for i, p := range strings.SplitN(v, ".", 3) {
			nums[i], _ = strconv.Atoi(p)
		}
		return
	}
	na, pa := core(a)
	nb, pb := core(b)
	if c := slices.Compare(na[:], nb[:]); c != 0 {
		return c
	}
	switch {
	case pa == pb:
		return 0
	case pa == "": // a release is newer than its pre-releases
		return 1
	case pb == "":
		return -1
	}
	ia, ib := strings.Split(pa, "."), strings.Split(pb, ".")
	for i := range min(len(ia), len(ib)) {
		x, errx := strconv.Atoi(ia[i])
		y, erry := strconv.Atoi(ib[i])
		switch {
		case errx == nil && erry == nil && x != y:
			return cmpInt(x, y)
		case errx == nil && erry != nil:
			return -1 // numeric identifiers sort first
		case errx != nil && erry == nil:
			return 1
		case errx != nil && ia[i] != ib[i]:
			return strings.Compare(ia[i], ib[i])
		}
	}
	return cmpInt(len(ia), len(ib))
}

func cmpInt(x, y int) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}
