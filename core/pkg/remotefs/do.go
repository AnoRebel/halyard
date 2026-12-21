package remotefs

import (
	"fmt"
	"strings"
)

// Request is one remote operation as the CLI and the daemon API take it.
// Path is GRANT/sub/path: the grant's ID or its folder name, then a path
// inside it. Local is the local file for get (destination) and put (source).
type Request struct {
	Op        string `json:"op"` // roots, list, stat, get, put, mkdir, remove
	Path      string `json:"path,omitempty"`
	Local     string `json:"local,omitempty"`
	Overwrite bool   `json:"overwrite,omitempty"`
}

// Result is what an operation returns; only the relevant field is set.
type Result struct {
	Roots   []Root  `json:"roots,omitempty"`
	Entries []Entry `json:"entries,omitempty"`
	Entry   *Entry  `json:"entry,omitempty"`
}

// Resolve splits GRANT/sub/path against roots (a grant ID, or a folder
// name that only one grant has).
func Resolve(roots []Root, p string) (grant, rest string, err error) {
	ref, rest, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	var hit []Root
	for _, r := range roots {
		if r.Grant == ref {
			return r.Grant, rest, nil
		}
		if r.Name == ref {
			hit = append(hit, r)
		}
	}
	switch len(hit) {
	case 0:
		return "", "", fmt.Errorf("no shared folder %q on that device (see: roots)", ref)
	case 1:
		return hit[0].Grant, rest, nil
	}
	return "", "", fmt.Errorf("several shared folders are named %q: use the grant ID", ref)
}

// Do runs r on c.
func Do(c *Client, r Request) (Result, error) {
	roots, err := c.Roots()
	if err != nil {
		return Result{}, err
	}
	if r.Op == "roots" {
		if roots == nil {
			roots = []Root{}
		}
		return Result{Roots: roots}, nil
	}
	g, p, err := Resolve(roots, r.Path)
	if err != nil {
		return Result{}, err
	}
	var e Entry
	switch r.Op {
	case "list":
		es, err := c.List(g, p)
		if es == nil {
			es = []Entry{}
		}
		return Result{Entries: es}, err
	case "stat":
		e, err = c.Stat(g, p)
	case "get":
		if r.Local == "" {
			return Result{}, fmt.Errorf("get needs a local destination")
		}
		e, err = c.Get(g, p, r.Local)
	case "put":
		if r.Local == "" {
			return Result{}, fmt.Errorf("put needs a local file")
		}
		e, err = c.Put(g, p, r.Local, r.Overwrite)
	case "mkdir":
		return Result{}, c.Mkdir(g, p)
	case "remove":
		return Result{}, c.Remove(g, p)
	default:
		return Result{}, fmt.Errorf("unknown operation %q", r.Op)
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Entry: &e}, nil
}
