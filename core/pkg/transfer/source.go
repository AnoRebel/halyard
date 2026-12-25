package transfer

import (
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Opener opens a source that isn't a path in the file system: Android hands
// apps content:// URIs, which only its own API can open. The caller closes
// the file, which may share its offset with other opens of the same source,
// so it is read by position (ReadAt) only.
type Opener func(source string) (*os.File, error)

// contentScheme marks the sources an Opener opens. One may end in "#name",
// the file's name for people (URL-escaped), which the opener doesn't see.
const contentScheme = "content://"

func (o Opener) open(source string) (*os.File, error) {
	if o == nil || !external(source) {
		return os.Open(source)
	}
	uri, _, _ := strings.Cut(source, "#")
	return o(uri)
}

func external(source string) bool { return strings.HasPrefix(source, contentScheme) }

// SourceName is the name a source is sent under: a path's last element, or
// the name a content:// source carries.
func SourceName(source string) string {
	if !external(source) {
		return filepath.Base(source)
	}
	uri, name, _ := strings.Cut(source, "#")
	if n, err := url.PathUnescape(name); err == nil {
		name = n
	}
	if name == "" {
		name = path.Base(uri)
	}
	// Another app chose the name: it stays one element of a path.
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < ' ' {
			return '_'
		}
		return r
	}, name)
	if name == "." || name == ".." {
		return "file"
	}
	return name
}

// stat describes an external source, which is always one file.
func (o Opener) stat(source string) (fs.FileInfo, error) {
	f, err := o.open(source)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

// Size is the total size of the files under inputs.
func (o Opener) Size(inputs []string) (int64, error) {
	var n int64
	err := walk(inputs, nil, o, func(_, _ string, info fs.FileInfo) error {
		if info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n, err
}
