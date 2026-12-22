package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// Host-mediated connections: a plugin dials only the host:port pairs its
// net:dial capabilities name, and gets a connection number.

type conns struct {
	mu   sync.Mutex
	next int
	m    map[int]net.Conn
}

const maxConns = 64

func (c *conns) add(n net.Conn) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[int]net.Conn{}
	}
	if len(c.m) >= maxConns {
		return 0, errors.New("too many open connections")
	}
	c.next++
	c.m[c.next] = n
	return c.next, nil
}

func (c *conns) get(id int) (net.Conn, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, ok := c.m[id]
	return n, ok
}

func (c *conns) drop(id int) {
	c.mu.Lock()
	n := c.m[id]
	delete(c.m, id)
	c.mu.Unlock()
	if n != nil {
		n.Close()
	}
}

func (c *conns) closeAll() {
	c.mu.Lock()
	for _, n := range c.m {
		n.Close()
	}
	c.m = nil
	c.mu.Unlock()
}

type netArgs struct {
	Addr   string `json:"addr,omitempty"`
	Conn   int    `json:"conn,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Max    int    `json:"max,omitempty"`
	WaitMS int    `json:"wait_ms,omitempty"`
	EOF    bool   `json:"eof,omitempty"`
}

// NetMethods are net.dial/write/read/close.
func NetMethods() map[string]HostFunc {
	return map[string]HostFunc{
		"net.dial": func(ctx context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a netArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			if !p.Caps.Has("net:dial", a.Addr) {
				return nil, ErrDenied
			}
			var d net.Dialer
			c, err := d.DialContext(ctx, "tcp", a.Addr)
			if err != nil {
				return nil, err
			}
			id, err := p.conns.add(c)
			if err != nil {
				c.Close()
			}
			return netArgs{Conn: id}, err
		},
		"net.write": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a netArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			c, ok := p.conns.get(a.Conn)
			if !ok {
				return nil, errors.New("no such connection")
			}
			c.SetWriteDeadline(time.Now().Add(p.limits.CallTimeout / 2))
			_, err := c.Write(a.Data)
			return nil, err
		},
		"net.read": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a netArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			c, ok := p.conns.get(a.Conn)
			if !ok {
				return nil, errors.New("no such connection")
			}
			if a.Max <= 0 || a.Max > p.limits.MaxMessage/2 {
				a.Max = p.limits.MaxMessage / 2
			}
			wait := min(time.Duration(a.WaitMS)*time.Millisecond, p.limits.CallTimeout/2)
			c.SetReadDeadline(time.Now().Add(max(wait, time.Millisecond)))
			buf := make([]byte, a.Max)
			n, err := c.Read(buf)
			var ne net.Error
			switch {
			case errors.As(err, &ne) && ne.Timeout():
				err = nil
			case errors.Is(err, io.EOF):
				return netArgs{Data: buf[:n], EOF: true}, nil
			}
			return netArgs{Data: buf[:n]}, err
		},
		"net.close": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a netArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			p.conns.drop(a.Conn)
			return nil, nil
		},
	}
}

// Transport dials through a plugin holding transport:scheme:<scheme>.
// Addresses are "<scheme>://rest". The plugin's path is unknown to
// Halyard, so it counts as a relay: only e2e sessions use it.
type Transport struct{ Registry *Registry }

func (Transport) Name() string { return "plugin" }
func (Transport) Relay() bool  { return true }
func (Transport) Listen(context.Context, string) (net.Listener, error) {
	return nil, errors.New("plugin transports only dial")
}

func (t Transport) Dial(ctx context.Context, addr string) (net.Conn, error) {
	scheme, _, ok := strings.Cut(addr, "://")
	if !ok {
		return nil, fmt.Errorf("plugin address %q has no scheme", addr)
	}
	ps := t.Registry.With("transport:scheme", scheme)
	if len(ps) == 0 {
		return nil, fmt.Errorf("no plugin handles %s://", scheme)
	}
	p := ps[0]
	var r netArgs
	if err := p.Call(ctx, "dial", netArgs{Addr: addr}, &r); err != nil {
		return nil, err
	}
	return &pluginConn{p: p, id: r.Conn, addr: addr}, nil
}

// pluginConn is a byte stream carried by a plugin's send/recv methods.
// ponytail: recv polls (a plugin call can't block for long, and calls to
// one plugin run one at a time), so a pending read delays a write by up
// to pollWait; a streaming ABI would remove that.
type pluginConn struct {
	p        *Plugin
	id       int
	addr     string
	mu       sync.Mutex
	buf      []byte
	eof      bool
	dl       sync.Mutex // guards rd, wd (mu is held through a whole Read)
	rd, wd   time.Time
	closeOne sync.Once
}

const pollWait = 50 * time.Millisecond

func (c *pluginConn) Read(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.buf) == 0 {
		if c.eof {
			return 0, io.EOF
		}
		if rd := c.deadline(&c.rd); !rd.IsZero() && time.Now().After(rd) {
			return 0, os.ErrDeadlineExceeded
		}
		ctx, cancel := context.Background(), context.CancelFunc(func() {})
		if rd := c.deadline(&c.rd); !rd.IsZero() {
			ctx, cancel = context.WithDeadline(ctx, rd) // a stalled plugin can't outlast the read deadline
		}
		var r netArgs
		err := c.p.Call(ctx, "recv", netArgs{Conn: c.id, Max: len(b), WaitMS: int(pollWait / time.Millisecond)}, &r)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, os.ErrDeadlineExceeded
		}
		if err != nil {
			return 0, err
		}
		c.buf, c.eof = r.Data, r.EOF
	}
	n := copy(b, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

func (c *pluginConn) Write(b []byte) (int, error) {
	const step = 256 << 10
	ctx := context.Background()
	if wd := c.deadline(&c.wd); !wd.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, wd)
		defer cancel()
	}
	for off := 0; off < len(b); off += step {
		end := min(off+step, len(b))
		if ctx.Err() != nil {
			return off, os.ErrDeadlineExceeded
		}
		if err := c.p.Call(ctx, "send", netArgs{Conn: c.id, Data: b[off:end]}, nil); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				err = os.ErrDeadlineExceeded
			}
			return off, err
		}
	}
	return len(b), nil
}

func (c *pluginConn) deadline(t *time.Time) time.Time {
	c.dl.Lock()
	defer c.dl.Unlock()
	return *t
}

func (c *pluginConn) setDeadline(t *time.Time, v time.Time) error {
	c.dl.Lock()
	*t = v
	c.dl.Unlock()
	return nil
}

func (c *pluginConn) Close() error {
	c.closeOne.Do(func() { c.p.Call(context.Background(), "close", netArgs{Conn: c.id}, nil) })
	return nil
}

type pluginAddr string

func (a pluginAddr) Network() string { return "plugin" }
func (a pluginAddr) String() string  { return string(a) }

func (c *pluginConn) LocalAddr() net.Addr  { return pluginAddr("plugin:" + c.p.Name) }
func (c *pluginConn) RemoteAddr() net.Addr { return pluginAddr(c.addr) }
func (c *pluginConn) SetDeadline(t time.Time) error {
	c.SetReadDeadline(t)
	return c.SetWriteDeadline(t)
}
func (c *pluginConn) SetReadDeadline(t time.Time) error  { return c.setDeadline(&c.rd, t) }
func (c *pluginConn) SetWriteDeadline(t time.Time) error { return c.setDeadline(&c.wd, t) }

// Blobs: during a storage call the host lends the plugin one stream,
// readable (blob.read: a file to store) or writable (blob.write: a stored
// object being fetched). Outside that call there is nothing to read.

type blob struct {
	r    io.ReaderAt
	size int64
	w    io.Writer
}

type blobArgs struct {
	Offset int64  `json:"offset,omitempty"`
	Length int    `json:"length,omitempty"`
	Data   []byte `json:"data,omitempty"`
	EOF    bool   `json:"eof,omitempty"`
}

// BlobMethods are blob.read and blob.write.
func BlobMethods() map[string]HostFunc {
	return map[string]HostFunc{
		"blob.read": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a blobArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			if p.blob == nil || p.blob.r == nil {
				return nil, ErrDenied
			}
			if a.Length <= 0 || a.Length > p.limits.MaxMessage/2 {
				a.Length = p.limits.MaxMessage / 2
			}
			if a.Offset < 0 || a.Offset >= p.blob.size {
				return blobArgs{EOF: true}, nil
			}
			buf := make([]byte, min(int64(a.Length), p.blob.size-a.Offset))
			n, err := p.blob.r.ReadAt(buf, a.Offset)
			if errors.Is(err, io.EOF) {
				err = nil
			}
			return blobArgs{Data: buf[:n], EOF: a.Offset+int64(n) >= p.blob.size}, err
		},
		"blob.write": func(_ context.Context, p *Plugin, raw json.RawMessage) (any, error) {
			var a blobArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			if p.blob == nil || p.blob.w == nil {
				return nil, ErrDenied
			}
			_, err := p.blob.w.Write(a.Data)
			return nil, err
		},
	}
}

// lend runs a plugin call with b lent as its blob.
func (p *Plugin) lend(ctx context.Context, b *blob, method string, params, out any) error {
	p.blobMu.Lock()
	defer p.blobMu.Unlock()
	p.blob = b
	defer func() { p.blob = nil }()
	return p.call(ctx, method, params, out, p.limits.StreamTimeout)
}

// StoreFile hands a finished, verified file to a storage-backend plugin
// (device receive target). name is the file's path in the transfer.
func StoreFile(ctx context.Context, p *Plugin, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	return p.lend(ctx, &blob{r: f, size: fi.Size()}, "store", map[string]any{"name": name, "size": fi.Size()}, nil)
}

// ObjectStore keeps objects (server drops) in a storage-backend plugin
// implementing put/get/delete.
type ObjectStore struct{ P *Plugin }

func (o ObjectStore) Put(ctx context.Context, id string, r io.ReaderAt, size int64) error {
	return o.P.lend(ctx, &blob{r: r, size: size}, "put", map[string]any{"id": id, "size": size}, nil)
}

// Get writes object id to w from byte offset on.
func (o ObjectStore) Get(ctx context.Context, id string, offset int64, w io.Writer) error {
	return o.P.lend(ctx, &blob{w: w}, "get", map[string]any{"id": id, "offset": offset}, nil)
}

func (o ObjectStore) Delete(ctx context.Context, id string) error {
	return o.P.Call(ctx, "delete", map[string]any{"id": id}, nil)
}
