package rendezvous

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/proto"
)

// httpRetryWindow is how long a stream keeps retrying a request that fails
// for network reasons before giving up.
const httpRetryWindow = 30 * time.Second

// httpStream is the client end of an HTTP-only stream (see proto.HTTPStreamHeader).
type httpStream struct {
	hc   *http.Client
	url  string // .../v1/http/s/ID
	stop chan struct{}
	once sync.Once

	wmu  sync.Mutex
	wseq int64

	rmu     sync.Mutex
	rseq    int64
	pending [][]byte
}

// toHTTP turns a ws(s) URL into the HTTP URL of the same server with path p.
func toHTTP(raw, p string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "ws", "http":
		u.Scheme = "http"
	case "wss", "https":
		u.Scheme = "https"
	default:
		return "", fmt.Errorf("rendezvous: unsupported URL scheme %q", u.Scheme)
	}
	u.Path, u.RawQuery = p, ""
	return u.String(), nil
}

// openHTTPStream opens a stream at open (POST) and returns it.
func openHTTPStream(ctx context.Context, hc *http.Client, open string, h http.Header) (*httpStream, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, open, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		req.Header[k] = v
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	id := resp.Header.Get(proto.HTTPStreamHeader)
	if id == "" {
		return nil, errors.New("no stream ID")
	}
	base, _ := url.Parse(open)
	base.Path = "/v1/http/s/" + url.PathEscape(id)
	return &httpStream{hc: hc, url: base.String(), stop: make(chan struct{})}, nil
}

var errPermanent = errors.New("permanent")

// retry runs try until it succeeds, fails permanently, or keeps failing for
// httpRetryWindow.
func (s *httpStream) retry(ctx context.Context, try func(context.Context) error) error {
	var first time.Time
	wait := 100 * time.Millisecond
	for {
		err := try(ctx)
		if err == nil || errors.Is(err, errPermanent) || errors.Is(err, io.EOF) || ctx.Err() != nil {
			return err
		}
		if first.IsZero() {
			first = time.Now()
		} else if time.Since(first) > httpRetryWindow {
			return err
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		case <-s.stop:
			return net.ErrClosed
		}
		wait = min(wait*2, 2*time.Second)
	}
}

func (s *httpStream) do(ctx context.Context, method, u string, body []byte, seq int64) (*http.Response, error) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-s.stop:
		case <-ctx.Done():
		}
		cancel()
	}()
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, err
	}
	if seq > 0 {
		req.Header.Set(proto.HTTPSeqHeader, strconv.FormatInt(seq, 10))
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = cancelBody{resp.Body, cancel}
	return resp, nil
}

type cancelBody struct {
	io.ReadCloser
	cancel func()
}

func (b cancelBody) Close() error { err := b.ReadCloser.Close(); b.cancel(); return err }

func seqOf(resp *http.Response) (int64, error) {
	return strconv.ParseInt(resp.Header.Get(proto.HTTPSeqHeader), 10, 64)
}

// WriteFrame sends one frame; it returns once the server has it.
func (s *httpStream) WriteFrame(ctx context.Context, f []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	seq := s.wseq + 1
	body := proto.AppendFrame(nil, f)
	err := s.retry(ctx, func(ctx context.Context) error {
		resp, err := s.do(ctx, http.MethodPost, s.url, body, seq)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusNoContent:
			return nil
		case http.StatusConflict:
			if last, err := seqOf(resp); err == nil && last >= seq {
				return nil // applied; the answer was lost
			}
			return fmt.Errorf("%w: stream out of step", errPermanent)
		case http.StatusGone, http.StatusNotFound:
			return fmt.Errorf("%w: %w", errPermanent, net.ErrClosed)
		}
		return fmt.Errorf("http stream: %s", resp.Status)
	})
	if err == nil {
		s.wseq = seq
	}
	return err
}

// ReadFrame returns the next frame; io.EOF once the server closed the stream.
func (s *httpStream) ReadFrame(ctx context.Context) ([]byte, error) {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	for len(s.pending) == 0 {
		err := s.retry(ctx, func(ctx context.Context) error {
			resp, err := s.do(ctx, http.MethodGet, s.url+"?after="+strconv.FormatInt(s.rseq, 10), nil, 0)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			switch resp.StatusCode {
			case http.StatusOK:
				last, err := seqOf(resp)
				if err != nil {
					return err
				}
				frames, err := proto.ReadFrames(resp.Body, proto.MaxRelayFrame)
				if err != nil {
					return err // read again from the same point
				}
				if int64(len(frames)) != last-s.rseq {
					return fmt.Errorf("%w: stream out of step", errPermanent)
				}
				s.pending, s.rseq = frames, last
				return nil
			case http.StatusNoContent:
				return nil
			case http.StatusGone:
				if reason, _ := io.ReadAll(io.LimitReader(resp.Body, 1024)); len(reason) > 0 {
					return fmt.Errorf("%w: %w: %s", errPermanent, ErrClosedByServer, reason)
				}
				return io.EOF
			case http.StatusNotFound:
				return io.EOF
			}
			return fmt.Errorf("http stream: %s", resp.Status)
		})
		if err != nil {
			return nil, err
		}
	}
	f := s.pending[0]
	s.pending = s.pending[1:]
	return f, nil
}

// Close ends the sending direction and stops waiting requests.
func (s *httpStream) Close() error {
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.url, nil); err == nil {
			if resp, err := s.hc.Do(req); err == nil {
				resp.Body.Close()
			}
		}
		close(s.stop)
	})
	return nil
}

// streamConn is a relay over an HTTP stream as a net.Conn. Deadlines apply
// to calls that start after they are set.
// ponytail: a deadline set during a blocked Read does not interrupt it; the
// engine sets them only around its handshake.
type streamConn struct {
	s   *httpStream
	buf []byte

	mu     sync.Mutex
	rd, wd time.Time
}

func deadlineCtx(t time.Time) (context.Context, context.CancelFunc) {
	if t.IsZero() {
		return context.WithCancel(context.Background())
	}
	return context.WithDeadline(context.Background(), t)
}

func timeoutErr(ctx context.Context, err error) error {
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("http stream: %w", os.ErrDeadlineExceeded)
	}
	return err
}

func (c *streamConn) Read(p []byte) (int, error) {
	if len(c.buf) == 0 {
		c.mu.Lock()
		ctx, cancel := deadlineCtx(c.rd)
		c.mu.Unlock()
		defer cancel()
		f, err := c.s.ReadFrame(ctx)
		if err != nil {
			return 0, timeoutErr(ctx, err)
		}
		c.buf = f
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

func (c *streamConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	ctx, cancel := deadlineCtx(c.wd)
	c.mu.Unlock()
	defer cancel()
	n := 0
	for len(p) > 0 {
		k := min(len(p), proto.MaxRelayFrame)
		if err := c.s.WriteFrame(ctx, p[:k]); err != nil {
			return n, timeoutErr(ctx, err)
		}
		n, p = n+k, p[k:]
	}
	return n, nil
}

func (c *streamConn) Close() error         { return c.s.Close() }
func (c *streamConn) LocalAddr() net.Addr  { return relayAddr("https") }
func (c *streamConn) RemoteAddr() net.Addr { return relayAddr("https") }
func (c *streamConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.rd, c.wd = t, t
	c.mu.Unlock()
	return nil
}
func (c *streamConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.rd = t
	c.mu.Unlock()
	return nil
}
func (c *streamConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.wd = t
	c.mu.Unlock()
	return nil
}
