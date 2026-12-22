package remotefs

import (
	"encoding/json"
	"errors"
	"io"
	"path"
	"slices"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// Server answers a remote device's file operations. Remote directory
// access resolves grants; folder sync resolves its pair's folder.
type Server struct {
	// Roots lists what the remote device may open.
	Roots func() ([]Root, error)
	// Open checks, for every operation, that grant may be used (for
	// writing, if write) and opens its folder. The caller closes it.
	Open func(grant string, write bool) (*Dir, error)
	// Allow, if set, is asked for every path an operation names (after
	// Open; dir tells a folder from a file): a path it refuses is denied,
	// and listings leave it out.
	Allow func(rel string, dir bool) bool
	// Audit, if set, records each operation and its result.
	Audit func(op, grant, path string, err error)
	// Local, if set, returns a chunk this device already has (by hash).
	Local  func(hash []byte) []byte
	Params chunk.Params
	// Custom answers request kinds this package doesn't know (folder sync's
	// own messages); its result is sent back as kind "ok".
	Custom func(kind string, extra json.RawMessage) (any, error)
}

// Serve runs requests until the connection ends. mode is the session's
// encryption mode (secure.CheckPath was applied by the caller), pairKey
// and sid come from the handshake.
func (s *Server) Serve(conn io.ReadWriteCloser, mode secure.Mode, pairKey, sid []byte) error {
	st, err := newStream(conn, mode, pairKey, sid, false)
	if err != nil {
		return err
	}
	if s.Params.Max == 0 {
		s.Params = chunk.Default
	}
	for {
		f, err := st.w.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if f.Chunk != nil {
			return ErrInvalid
		}
		var r req
		if f.Decode(&r) != nil {
			return ErrInvalid
		}
		err = s.handle(st, f.Kind, r)
		if s.Audit != nil && f.Kind != "roots" {
			s.Audit(f.Kind, r.Grant, r.Path, err)
		}
		if err != nil {
			if errors.Is(err, errBroken) {
				return err
			}
			if err := st.fail(err); err != nil {
				return err
			}
		}
	}
}

// errBroken wraps failures after which the connection is out of step.
var errBroken = errors.New("remote: connection broken")

func broken(err error) error {
	if err == nil {
		return nil
	}
	return errors.Join(errBroken, err)
}

func (s *Server) handle(st *stream, kind string, r req) error {
	if kind == "roots" {
		rs, err := s.Roots()
		if err != nil {
			return err
		}
		return broken(st.w.Send("roots", struct {
			Roots []Root `json:"roots"`
		}{rs}))
	}
	write := kind == "write" || kind == "mkdir" || kind == "remove" || kind == "rename"
	switch kind {
	case "list", "stat", "read", "write", "mkdir", "remove", "rename":
	default:
		if s.Custom == nil {
			return ErrInvalid
		}
		v, err := s.Custom(kind, r.Extra)
		if err != nil {
			return err
		}
		return broken(st.w.Send("ok", v))
	}
	d, err := s.Open(r.Grant, write)
	if err != nil {
		return err
	}
	defer d.Close()
	if s.Allow != nil {
		dir := kind == "list" || kind == "mkdir"
		if kind == "stat" || kind == "remove" || kind == "rename" {
			if e, err := d.Stat(r.Path); err == nil {
				dir = e.Type == "dir"
			}
		}
		if !s.Allow(r.Path, dir) || kind == "rename" && !s.Allow(r.To, dir) {
			return ErrDenied
		}
	}
	switch kind {
	case "list":
		es, err := d.List(r.Path)
		if err != nil {
			return err
		}
		if s.Allow != nil {
			es = slices.DeleteFunc(es, func(e Entry) bool { return !s.Allow(path.Join(r.Path, e.Name), e.Type == "dir") })
		}
		return broken(st.w.Send("list", struct {
			Entries []Entry `json:"entries"`
		}{es}))
	case "stat":
		e, err := d.Stat(r.Path)
		if err != nil {
			return err
		}
		return broken(st.w.Send("stat", struct {
			Entry Entry `json:"entry"`
		}{e}))
	case "read":
		f, e, err := d.Open(r.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		cs, err := Chunks(f, s.Params)
		if err != nil {
			return err
		}
		if err := st.w.Send("file", fileMsg{Entry: e, Chunks: cs}); err != nil {
			return broken(err)
		}
		var n needMsg
		if err := st.expect("need", &n); err != nil {
			return broken(err)
		}
		if err := st.sendFrom(f, cs, n.Idx); err != nil {
			if errors.Is(err, ErrChanged) || errors.Is(err, ErrInvalid) {
				return err // reported; the client stops reading chunks
			}
			return broken(err)
		}
		return broken(st.w.Send("end", struct{}{}))
	case "write":
		if e, err := d.Stat(r.Path); err == nil && (e.Type == "dir" || !r.Overwrite) {
			if e.Type == "dir" {
				return ErrDenied
			}
			return ErrExists
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		part, name, err := d.Part(r.Path, ContentID(r.Chunks))
		if err != nil {
			return err
		}
		defer part.Close()
		if err := st.receiveInto(part, r.Chunks, s.Local); err != nil {
			return broken(err)
		}
		if err := d.Commit(name, r.Path, r.Entry.Mode, r.Entry.MTime); err != nil {
			return err
		}
		e, err := d.Stat(r.Path)
		if err != nil {
			return err
		}
		return broken(st.w.Send("ok", struct {
			Entry Entry `json:"entry"`
		}{e}))
	case "mkdir":
		err = d.Mkdir(r.Path)
	case "remove":
		err = d.Remove(r.Path)
	case "rename":
		err = d.Rename(r.Path, r.To)
	}
	if err != nil {
		return err
	}
	return broken(st.w.Send("ok", struct{}{}))
}
