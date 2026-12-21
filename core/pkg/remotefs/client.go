package remotefs

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// Client makes requests on one connection, one at a time.
type Client struct {
	st     *stream
	c      io.Closer
	Params chunk.Params
	// Local, if set, supplies chunks this device already has when reading.
	Local func(hash []byte) []byte
}

// NewClient wraps an authenticated connection (the handshake's initiator).
func NewClient(conn io.ReadWriteCloser, mode secure.Mode, pairKey, sid []byte) (*Client, error) {
	st, err := newStream(conn, mode, pairKey, sid, true)
	if err != nil {
		return nil, err
	}
	return &Client{st: st, c: conn, Params: chunk.Default}, nil
}

// Moved is how many chunk bytes this connection has sent and received.
func (c *Client) Moved() int64 { return c.st.moved }

// Close ends the connection.
func (c *Client) Close() error { return c.c.Close() }

func (c *Client) call(kind string, r req, out string, v any) error {
	if err := c.st.w.Send(kind, r); err != nil {
		return err
	}
	return c.st.expect(out, v)
}

// Call sends a request the server answers with its Custom handler.
func (c *Client) Call(kind string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return c.call(kind, req{Extra: b}, "ok", out)
}

// Roots lists the grants this device may use on the remote device.
func (c *Client) Roots() ([]Root, error) {
	var m struct {
		Roots []Root `json:"roots"`
	}
	return m.Roots, c.call("roots", req{}, "roots", &m)
}

// List lists a folder.
func (c *Client) List(grant, path string) ([]Entry, error) {
	var m struct {
		Entries []Entry `json:"entries"`
	}
	return m.Entries, c.call("list", req{Grant: grant, Path: path}, "list", &m)
}

// Stat describes a file or folder.
func (c *Client) Stat(grant, path string) (Entry, error) {
	var m struct {
		Entry Entry `json:"entry"`
	}
	return m.Entry, c.call("stat", req{Grant: grant, Path: path}, "stat", &m)
}

// Mkdir creates a folder; Remove deletes a file or empty folder; Rename
// moves a file. They need a read-write grant.
func (c *Client) Mkdir(grant, path string) error {
	return c.call("mkdir", req{Grant: grant, Path: path}, "ok", nil)
}

func (c *Client) Remove(grant, path string) error {
	return c.call("remove", req{Grant: grant, Path: path}, "ok", nil)
}

func (c *Client) Rename(grant, from, to string) error {
	return c.call("rename", req{Grant: grant, Path: from, To: to}, "ok", nil)
}

// GetInto reads a remote file into name inside dst: chunks go to a part
// file (kept if interrupted, so a retry asks only for what's missing),
// verified, then renamed into place. It returns the remote file's entry
// and its chunks.
func (c *Client) GetInto(grant, path string, dst *Dir, name string) (Entry, []manifest.Chunk, error) {
	if err := c.st.w.Send("read", req{Grant: grant, Path: path}); err != nil {
		return Entry{}, nil, err
	}
	var m fileMsg
	if err := c.st.expect("file", &m); err != nil {
		return Entry{}, nil, err
	}
	part, pname, err := dst.Part(name, ContentID(m.Chunks))
	if err != nil {
		c.st.w.Send("need", needMsg{}) // keep the connection in step
		c.st.expect("end", nil)
		return Entry{}, nil, err
	}
	defer part.Close()
	if err := c.st.receiveInto(part, m.Chunks, c.Local); err != nil {
		return Entry{}, nil, err
	}
	if err := c.st.expect("end", nil); err != nil {
		return Entry{}, nil, err
	}
	return m.Entry, m.Chunks, dst.Commit(pname, name, m.Entry.Mode, m.Entry.MTime)
}

// Get reads a remote file to the local path dst.
func (c *Client) Get(grant, path, dst string) (Entry, error) {
	abs, err := filepath.Abs(dst)
	if err != nil {
		return Entry{}, err
	}
	d, err := OpenDir(filepath.Dir(abs))
	if err != nil {
		return Entry{}, err
	}
	defer d.Close()
	e, _, err := c.GetInto(grant, path, d, filepath.Base(abs))
	return e, err
}

// PutFrom writes f (described by e, cut into cs) to a remote path.
// Without overwrite, an existing remote file is ErrExists.
func (c *Client) PutFrom(grant, path string, f io.ReaderAt, e Entry, cs []manifest.Chunk, overwrite bool) (Entry, error) {
	if err := c.st.w.Send("write", req{Grant: grant, Path: path, Entry: e, Chunks: cs, Overwrite: overwrite}); err != nil {
		return Entry{}, err
	}
	var n needMsg
	if err := c.st.expect("need", &n); err != nil {
		return Entry{}, err
	}
	if err := c.st.sendFrom(f, cs, n.Idx); err != nil {
		return Entry{}, err // the server can't continue either: the connection is done
	}
	var m struct {
		Entry Entry `json:"entry"`
	}
	return m.Entry, c.st.expect("ok", &m)
}

// Put writes the local file src to a remote path.
func (c *Client) Put(grant, path, src string, overwrite bool) (Entry, error) {
	f, err := os.Open(src)
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return Entry{}, err
	}
	if !fi.Mode().IsRegular() {
		return Entry{}, ErrInvalid
	}
	cs, err := Chunks(f, c.Params)
	if err != nil {
		return Entry{}, err
	}
	return c.PutFrom(grant, path, f, entry(path, fi), cs, overwrite)
}
