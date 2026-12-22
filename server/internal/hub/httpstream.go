package hub

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/AnoRebel/halyard/core/pkg/proto"
)

// HTTP-only mode (protocol: core/pkg/proto/httpstream.go).
const (
	pollWait      = 25 * time.Second // a GET waits this long for frames
	streamIdle    = 60 * time.Second // a stream with no requests this long is closed
	streamBufSize = 4 << 20          // bytes buffered per direction
	// streamsPerIP bounds the open streams of one client address (each can
	// buffer 2 × streamBufSize): a control stream and its relays, for
	// several devices behind one address.
	streamsPerIP = 64
)

// frameConn is one device connection, WebSocket or HTTP stream.
type frameConn interface {
	Read(ctx context.Context) ([]byte, error)
	Write(ctx context.Context, b []byte) error
	Close(reason string)
}

type wsConn struct {
	ws  *websocket.Conn
	typ websocket.MessageType
}

func (c wsConn) Read(ctx context.Context) ([]byte, error) {
	_, b, err := c.ws.Read(ctx)
	return b, err
}
func (c wsConn) Write(ctx context.Context, b []byte) error { return c.ws.Write(ctx, c.typ, b) }

// Close ends the connection; a reason marks an abnormal end and reaches the
// device as the close reason (WebSocket limit: 123 bytes).
func (c wsConn) Close(reason string) {
	if reason == "" {
		c.ws.Close(websocket.StatusNormalClosure, "")
		return
	}
	c.ws.Close(websocket.StatusPolicyViolation, reason[:min(len(reason), 123)])
}

type outFrame struct {
	seq int64
	b   []byte
}

// stream is the server end of an HTTP stream. Frames from the client wait
// in in until Read; frames for the client wait in out until a GET
// acknowledges them. Both are bounded by streamBufSize.
type stream struct {
	h    *Hub
	id   string
	ip   string // the client address that opened it
	stop context.CancelFunc

	// guarded by h.mu
	in           [][]byte
	inBytes      int
	inSeq        int64 // last POST applied
	out          []outFrame
	outBytes     int
	outSeq       int64
	clientClosed bool   // DELETE: no more frames from the client
	closed       bool   // the server side ended
	reason       string // why, if not a normal end (sent with 410)
	lastSeen     time.Time
	wake         chan struct{} // closed on any change
}

// changedLocked wakes everyone waiting on s.
func (s *stream) changedLocked() {
	close(s.wake)
	s.wake = make(chan struct{})
}

// waitLocked releases h.mu until s changes, ctx ends, or d passes; it
// reports false when it gave up.
func (s *stream) waitLocked(ctx context.Context, d <-chan time.Time) bool {
	w := s.wake
	s.h.mu.Unlock()
	defer s.h.mu.Lock()
	select {
	case <-w:
		return true
	case <-ctx.Done():
	case <-d:
	}
	return false
}

func (s *stream) Read(ctx context.Context) ([]byte, error) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	for len(s.in) == 0 {
		if s.clientClosed || s.closed {
			return nil, io.EOF
		}
		if !s.waitLocked(ctx, nil) {
			return nil, ctx.Err()
		}
	}
	b := s.in[0]
	s.in = s.in[1:]
	s.inBytes -= len(b)
	s.changedLocked()
	return b, nil
}

func (s *stream) Write(ctx context.Context, b []byte) error {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	for s.outBytes > 0 && s.outBytes+len(b) > streamBufSize {
		if s.closed {
			return io.ErrClosedPipe
		}
		if !s.waitLocked(ctx, nil) {
			return ctx.Err()
		}
	}
	if s.closed {
		return io.ErrClosedPipe
	}
	s.outSeq++
	s.out = append(s.out, outFrame{s.outSeq, b})
	s.outBytes += len(b)
	s.changedLocked()
	return nil
}

// Close ends the server side; the client still receives what is buffered,
// then the reason.
func (s *stream) Close(reason string) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	if !s.closed {
		s.reason = reason
	}
	s.closeLocked()
}

func (s *stream) closeLocked() {
	if !s.closed {
		s.closed = true
		s.stop()
		s.changedLocked()
	}
}

// newStream registers a stream whose server side runs serve.
func (h *Hub) newStream(w http.ResponseWriter, ip string, serve func(ctx context.Context, s *stream)) {
	ctx, stop := context.WithCancel(context.Background())
	s := &stream{h: h, id: random(), ip: ip, stop: stop, wake: make(chan struct{}), lastSeen: h.now()}
	h.mu.Lock()
	h.streams[s.id] = s
	h.mu.Unlock()
	go func() {
		serve(ctx, s)
		s.Close("")
	}()
	w.Header().Set(proto.HTTPStreamHeader, s.id)
	w.WriteHeader(http.StatusCreated)
}

func (h *Hub) streamOf(w http.ResponseWriter, r *http.Request) *stream {
	h.mu.Lock()
	defer h.mu.Unlock()
	ip := h.clientIP(r)
	if h.tooManyMissesLocked(ip) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many unknown streams; try again in a minute", http.StatusTooManyRequests)
		return nil
	}
	s := h.streams[r.PathValue("id")]
	if s == nil {
		h.missLocked(ip)
		http.Error(w, "unknown stream", http.StatusNotFound)
		return nil
	}
	s.lastSeen = h.now()
	return s
}

// allowStream refuses a new stream to a client address that has
// streamsPerIP open.
func (h *Hub) allowStream(w http.ResponseWriter, r *http.Request) bool {
	ip := h.clientIP(r)
	n := 0
	h.mu.Lock()
	// ponytail: a scan of all streams per new stream; index by IP if streams number in the many thousands
	for _, s := range h.streams {
		if s.ip == ip && !s.closed {
			n++
		}
	}
	h.mu.Unlock()
	if n >= streamsPerIP {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many open streams from this address", http.StatusTooManyRequests)
		return false
	}
	return true
}

func (h *Hub) serveHTTPControl(w http.ResponseWriter, r *http.Request) {
	if !h.allowConnect(w, r) || !h.allowStream(w, r) {
		return
	}
	via := h.viaOf(r)
	h.newStream(w, via.ip, func(ctx context.Context, s *stream) { h.control(ctx, via, s) })
}

func (h *Hub) serveHTTPRelay(w http.ResponseWriter, r *http.Request) {
	if !h.allowConnect(w, r) || !h.allowStream(w, r) {
		return
	}
	me, peer, ok := h.joinRelay(w, r)
	if !ok {
		return
	}
	h.newStream(w, h.clientIP(r), func(ctx context.Context, s *stream) { h.splice(ctx, me, peer, s) })
}

// streamPost accepts frames from the client (Halyard-Seq numbered).
func (h *Hub) streamPost(w http.ResponseWriter, r *http.Request) {
	s := h.streamOf(w, r)
	if s == nil {
		return
	}
	seq, err := strconv.ParseInt(r.Header.Get(proto.HTTPSeqHeader), 10, 64)
	if err != nil || seq < 1 {
		http.Error(w, "missing "+proto.HTTPSeqHeader, http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, proto.MaxRelayFrame+1024))
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	frames, err := proto.ReadFrames(bytes.NewReader(body), proto.MaxRelayFrame)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	n := 0
	for _, f := range frames {
		n += len(f)
	}
	deadline := time.After(pollWait)
	h.mu.Lock()
	defer h.mu.Unlock()
	for {
		switch {
		case seq <= s.inSeq: // a retry of what was applied
			w.WriteHeader(http.StatusNoContent)
			return
		case seq != s.inSeq+1:
			w.Header().Set(proto.HTTPSeqHeader, strconv.FormatInt(s.inSeq, 10))
			w.WriteHeader(http.StatusConflict)
			return
		case s.closed || s.clientClosed:
			http.Error(w, "stream closed", http.StatusGone)
			return
		case s.inBytes == 0 || s.inBytes+n <= streamBufSize:
			s.in = append(s.in, frames...)
			s.inBytes += n
			s.inSeq = seq
			s.changedLocked()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !s.waitLocked(r.Context(), deadline) {
			http.Error(w, "busy, retry", http.StatusServiceUnavailable)
			return
		}
	}
}

// streamGet acknowledges frames up to ?after= and returns the next ones.
func (h *Hub) streamGet(w http.ResponseWriter, r *http.Request) {
	s := h.streamOf(w, r)
	if s == nil {
		return
	}
	after, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if err != nil {
		http.Error(w, "missing after", http.StatusBadRequest)
		return
	}
	status, body, last := h.nextFrames(r.Context(), s, after)
	// Written after the hub's lock is released, within a bounded time: a
	// client that reads slowly holds up only its own request.
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(pollWait))
	switch status {
	case http.StatusOK:
		w.Header().Set(proto.HTTPSeqHeader, strconv.FormatInt(last, 10))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(body)
	case http.StatusGone:
		w.WriteHeader(status) // body: the reason, empty for a normal end
		w.Write(body)
	case http.StatusBadRequest:
		http.Error(w, "after is ahead of the stream", status)
	default:
		w.WriteHeader(status)
	}
}

// nextFrames acknowledges s's frames up to after and waits for the next
// ones; it returns the status to answer with and, for 200, the frames and
// the last one's number (for 410, the reason).
func (h *Hub) nextFrames(ctx context.Context, s *stream, after int64) (status int, body []byte, last int64) {
	deadline := time.After(pollWait)
	h.mu.Lock()
	defer h.mu.Unlock()
	if after > s.outSeq {
		return http.StatusBadRequest, nil, 0
	}
	for len(s.out) > 0 && s.out[0].seq <= after { // acknowledged
		s.outBytes -= len(s.out[0].b)
		s.out = s.out[1:]
		s.changedLocked()
	}
	for len(s.out) == 0 {
		if s.closed {
			return http.StatusGone, []byte(s.reason), 0
		}
		if !s.waitLocked(ctx, deadline) {
			return http.StatusNoContent, nil, 0
		}
	}
	last = after
	for _, f := range s.out {
		if len(body) > 0 && len(body)+len(f.b) > proto.MaxRelayFrame {
			break
		}
		body = proto.AppendFrame(body, f.b)
		last = f.seq
	}
	return http.StatusOK, body, last
}

// streamDelete ends the client's direction.
func (h *Hub) streamDelete(w http.ResponseWriter, r *http.Request) {
	s := h.streamOf(w, r)
	if s == nil {
		return
	}
	h.mu.Lock()
	s.clientClosed = true
	s.changedLocked()
	h.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// expireStreamsLocked closes idle streams and forgets finished ones.
func (h *Hub) expireStreamsLocked(now time.Time) {
	for id, s := range h.streams {
		idle := now.Sub(s.lastSeen) > streamIdle
		if idle {
			s.clientClosed = true
			s.closeLocked()
		}
		if s.closed && (idle || len(s.out) == 0) {
			delete(h.streams, id)
		}
	}
}
