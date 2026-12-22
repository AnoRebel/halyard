package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/grants"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
)

// Capability kinds. Each is "kind" or "kind:argument".
var kinds = map[string]bool{ // true: takes an argument
	"fs:read":            true, // fs:read:/abs/folder
	"fs:write":           true, // fs:write:/abs/folder (also allows reading it)
	"net:dial":           true, // net:dial:host:port
	"session:hook":       true, // session:hook:done | failed | *
	"manifest:transform": false,
	"storage:namespace":  true, // storage:namespace:<name>, the plugin's own data
	"discovery:provide":  false,
	"transport:scheme":   true, // transport:scheme:<scheme>, addresses "<scheme>://..."
	"storage:backend":    false,
	"auth:check":         false,
}

// Cap is one approved capability.
type Cap struct{ Kind, Arg string }

func (c Cap) String() string {
	if c.Arg == "" {
		return c.Kind
	}
	return c.Kind + ":" + c.Arg
}

// Caps is a plugin's approved capability set.
type Caps []Cap

// ParseCaps reads capability strings, refusing unknown kinds and bad
// arguments (folders must be absolute).
func ParseCaps(ss []string) (Caps, error) {
	var cs Caps
	for _, s := range ss {
		c, err := parseCap(s)
		if err != nil {
			return nil, err
		}
		cs = append(cs, c)
	}
	return cs, nil
}

func parseCap(s string) (Cap, error) {
	for k, takesArg := range kinds {
		switch {
		case !takesArg && s == k:
			return Cap{Kind: k}, nil
		case takesArg && strings.HasPrefix(s, k+":") && len(s) > len(k)+1:
			c := Cap{Kind: k, Arg: s[len(k)+1:]}
			switch k {
			case "fs:read", "fs:write":
				if !filepath.IsAbs(c.Arg) {
					return Cap{}, fmt.Errorf("capability %q: the folder must be an absolute path", s)
				}
				c.Arg = filepath.Clean(c.Arg)
			case "storage:namespace":
				if !storageName(c.Arg) {
					return Cap{}, fmt.Errorf("capability %q: a namespace is one name of A-Z a-z 0-9 . _ - (not . or ..)", s)
				}
			case "net:dial":
				if _, _, err := net.SplitHostPort(c.Arg); err != nil {
					return Cap{}, fmt.Errorf("capability %q: want host:port", s)
				}
			}
			return c, nil
		}
	}
	return Cap{}, fmt.Errorf("unknown capability %q", s)
}

// Strings is the inverse of ParseCaps.
func (cs Caps) Strings() []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.String()
	}
	return out
}

// Has reports whether the exact capability kind (and argument, if given;
// "*" matches any for session hooks) is approved.
func (cs Caps) Has(kind, arg string) bool {
	return slices.ContainsFunc(cs, func(c Cap) bool {
		return c.Kind == kind && (c.Arg == arg || (kind == "session:hook" && c.Arg == "*"))
	})
}

// Missing lists capabilities in want that cs doesn't hold.
func (cs Caps) Missing(want Caps) Caps {
	var m Caps
	for _, c := range want {
		if !slices.Contains(cs, c) {
			m = append(m, c)
		}
	}
	return m
}

// folder opens the granted folder containing abs, for writing or reading
// (fs:write also allows reading), and returns abs relative to it. Escapes
// are refused lexically here and by os.Root (symlinks) in the Dir.
func (cs Caps) folder(abs string, write bool) (*remotefs.Dir, string, error) {
	if !filepath.IsAbs(abs) {
		return nil, "", ErrDenied
	}
	abs = filepath.Clean(abs)
	for _, c := range cs {
		if c.Kind != "fs:write" && (write || c.Kind != "fs:read") {
			continue
		}
		rel, err := filepath.Rel(c.Arg, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		root, err := grants.CanonicalRoot(c.Arg)
		if err != nil {
			return nil, "", ErrDenied
		}
		d, err := remotefs.OpenDir(root)
		if err != nil {
			return nil, "", ErrDenied
		}
		return d, filepath.ToSlash(rel), nil
	}
	return nil, "", ErrDenied
}

type fsArgs struct {
	Path string `json:"path"`
	Data []byte `json:"data,omitempty"` // base64 in JSON
}

// FSMethods are the file host methods: fs.list, fs.read, fs.write, each
// confined to the plugin's fs:read / fs:write folders.
func FSMethods() map[string]HostFunc {
	return map[string]HostFunc{
		"fs.list": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a fsArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			d, rel, err := p.Caps.folder(a.Path, false)
			if err != nil {
				return nil, err
			}
			defer d.Close()
			return d.List(rel)
		},
		"fs.read": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a fsArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			d, rel, err := p.Caps.folder(a.Path, false)
			if err != nil {
				return nil, err
			}
			defer d.Close()
			f, e, err := d.Open(rel)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			if e.Size > int64(p.limits.MaxMessage/2) { // base64 grows it by a third
				return nil, fmt.Errorf("%s is too large to read in one call", a.Path)
			}
			b, err := io.ReadAll(f)
			return fsArgs{Path: a.Path, Data: b}, err
		},
		"fs.write": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a fsArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			d, rel, err := p.Caps.folder(a.Path, true)
			if err != nil {
				return nil, err
			}
			defer d.Close()
			return nil, d.WriteFile(rel, a.Data)
		},
	}
}
