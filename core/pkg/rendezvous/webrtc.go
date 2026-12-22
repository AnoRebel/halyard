package rendezvous

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"

	"github.com/AnoRebel/halyard/core/pkg/proto"
)

// TransportWebRTC names WebRTC data-channel endpoints; the address is the
// peer's device ID. Browsers reach Go devices this way. It is not tried
// automatically for Go peers (hole-punched QUIC does the same job without
// SCTP); dial it with an explicit "webrtc:DEVICE-ID" address.
const TransportWebRTC = "webrtc"

// Data-channel framing: messages carry at most dcMessage bytes (browsers
// handle 16 KiB everywhere); writes wait while more than dcHigh bytes are
// queued, until it drops below dcLow.
const (
	dcMessage = 16 << 10
	dcHigh    = 1 << 20
	dcLow     = 256 << 10
	dcLabel   = "halyard"
)

// WebRTCTransport connects devices over a WebRTC data channel, with offer
// and answer signaled through the rendezvous server and the server's STUN
// for ICE. It is the only reader of the client's offer and answer signals.
type WebRTCTransport struct {
	Client *Client

	once    sync.Once
	mu      sync.Mutex
	waiting map[string]sdpWaiter // by signaling session
	ln      *dcListener
	answers map[string]int // offers being answered, by sender
}

// At most maxAnswers offers are answered at once, maxAnswersPer from one
// device; offers beyond that are dropped (the sender's dial times out).
const (
	maxAnswers    = 16
	maxAnswersPer = 4
)

// admit counts an offer from a device in; false if it must be dropped.
func (w *WebRTCTransport) admit(from string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	total := 0
	for _, n := range w.answers {
		total += n
	}
	if total >= maxAnswers || w.answers[from] >= maxAnswersPer {
		return false
	}
	if w.answers == nil {
		w.answers = map[string]int{}
	}
	w.answers[from]++
	return true
}

// answered counts an offer from a device out again.
func (w *WebRTCTransport) answered(from string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.answers[from]--; w.answers[from] <= 0 {
		delete(w.answers, from)
	}
}

type sdpWaiter struct {
	peer  string
	reply chan proto.SDPData
}

// NewWebRTC serves WebRTC sessions signaled through c.
func NewWebRTC(c *Client) *WebRTCTransport {
	return &WebRTCTransport{Client: c, waiting: map[string]sdpWaiter{}}
}

func (w *WebRTCTransport) Name() string { return TransportWebRTC }
func (w *WebRTCTransport) Relay() bool  { return false }

func (w *WebRTCTransport) start() {
	w.once.Do(func() {
		go func() {
			for s := range w.Client.Signals(proto.SignalAnswer) {
				var d proto.SDPData
				if json.Unmarshal(s.Data, &d) != nil {
					continue
				}
				w.mu.Lock()
				wt, ok := w.waiting[d.Session]
				w.mu.Unlock()
				if ok && wt.peer == s.From {
					select {
					case wt.reply <- d:
					default:
					}
				}
			}
		}()
		go func() {
			for s := range w.Client.Signals(proto.SignalOffer) {
				var d proto.SDPData
				if json.Unmarshal(s.Data, &d) != nil {
					continue
				}
				w.mu.Lock()
				ln := w.ln
				w.mu.Unlock()
				if ln != nil && w.admit(s.From) {
					go func() {
						defer w.answered(s.From)
						w.answer(ln, s.From, d)
					}()
				}
			}
		}()
	})
}

func (w *WebRTCTransport) newPC() (*webrtc.PeerConnection, error) {
	var se webrtc.SettingEngine
	se.DetachDataChannels()
	se.SetIncludeLoopbackCandidate(true) // devices on one machine (and tests)
	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))
	var cfg webrtc.Configuration
	if s := w.Client.STUN(); s != "" {
		cfg.ICEServers = []webrtc.ICEServer{{URLs: []string{"stun:" + s}}}
	}
	return api.NewPeerConnection(cfg)
}

// gathered sets d as the local description and returns it with every ICE
// candidate (non-trickle).
func gathered(ctx context.Context, pc *webrtc.PeerConnection, d webrtc.SessionDescription) (string, error) {
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(d); err != nil {
		return "", err
	}
	select {
	case <-done:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return pc.LocalDescription().SDP, nil
}

// Dial opens a data channel to the device peerID.
func (w *WebRTCTransport) Dial(ctx context.Context, peerID string) (net.Conn, error) {
	w.start()
	pc, err := w.newPC()
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			pc.Close()
		}
	}()
	dc, err := pc.CreateDataChannel(dcLabel, nil) // ordered, reliable
	if err != nil {
		return nil, err
	}
	opened := openedChannel(dc)
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return nil, err
	}
	sdp, err := gathered(ctx, pc, offer)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 12)
	rand.Read(b)
	sid := base64.RawURLEncoding.EncodeToString(b)
	wt := sdpWaiter{peer: peerID, reply: make(chan proto.SDPData, 1)}
	w.mu.Lock()
	w.waiting[sid] = wt
	w.mu.Unlock()
	defer func() { w.mu.Lock(); delete(w.waiting, sid); w.mu.Unlock() }()
	if err := w.Client.Signal(ctx, peerID, proto.SignalOffer, proto.SDPData{Session: sid, SDP: sdp}); err != nil {
		return nil, err
	}
	var ans proto.SDPData
	select {
	case ans = <-wt.reply:
	case <-ctx.Done():
		return nil, fmt.Errorf("webrtc: the peer did not answer: %w", ctx.Err())
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans.SDP}); err != nil {
		return nil, err
	}
	c, err := waitOpen(ctx, pc, dc, opened, sdp, ans.SDP)
	if err != nil {
		return nil, err
	}
	ok = true
	return c, nil
}

// answer accepts an offer from a device: the server stamps From, but anyone
// on the server may offer; the session handshake decides who may transfer.
func (w *WebRTCTransport) answer(ln *dcListener, from string, d proto.SDPData) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pc, err := w.newPC()
	if err != nil {
		return
	}
	dcs := make(chan *webrtc.DataChannel, 1)
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() == dcLabel {
			select {
			case dcs <- dc:
			default:
			}
		}
	})
	fail := func() { pc.Close() }
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: d.SDP}); err != nil {
		fail()
		return
	}
	a, err := pc.CreateAnswer(nil)
	if err != nil {
		fail()
		return
	}
	sdp, err := gathered(ctx, pc, a)
	if err != nil {
		fail()
		return
	}
	if err := w.Client.Signal(ctx, from, proto.SignalAnswer, proto.SDPData{Session: d.Session, SDP: sdp}); err != nil {
		fail()
		return
	}
	var dc *webrtc.DataChannel
	select {
	case dc = <-dcs:
	case <-ctx.Done():
		fail()
		return
	}
	c, err := waitOpen(ctx, pc, dc, openedChannel(dc), d.SDP, sdp)
	if err != nil {
		fail()
		return
	}
	select {
	case ln.conns <- c:
	case <-ln.done:
		c.Close()
	}
}

// openedChannel signals when dc opens (or already is open).
func openedChannel(dc *webrtc.DataChannel) <-chan struct{} {
	ch := make(chan struct{})
	var once sync.Once
	dc.OnOpen(func() { once.Do(func() { close(ch) }) })
	if dc.ReadyState() == webrtc.DataChannelStateOpen {
		once.Do(func() { close(ch) })
	}
	return ch
}

func waitOpen(ctx context.Context, pc *webrtc.PeerConnection, dc *webrtc.DataChannel, opened <-chan struct{}, offerSDP, answerSDP string) (*dcConn, error) {
	select {
	case <-opened:
	case <-ctx.Done():
		return nil, fmt.Errorf("webrtc: no connection: %w", ctx.Err())
	}
	rw, err := dc.DetachWithDeadline()
	if err != nil {
		return nil, err
	}
	cb, err := fingerprintBinding(offerSDP, answerSDP)
	if err != nil {
		return nil, err
	}
	c := &dcConn{pc: pc, dc: dc, rw: rw, binding: cb, low: make(chan struct{}, 1)}
	dc.SetBufferedAmountLowThreshold(dcLow)
	dc.OnBufferedAmountLow(func() {
		select {
		case c.low <- struct{}{}:
		default:
		}
	})
	return c, nil
}

// fingerprintBinding is the channel binding of a WebRTC connection: a hash
// of the DTLS certificate fingerprints in the offer and the answer. WebRTC
// checks each DTLS certificate against the other side's SDP, so if the
// signaling path swapped a fingerprint to sit in the middle, the two ends
// compute different bindings and the session handshake fails. (Browsers can
// compute it from the SDP; they cannot export DTLS keying material.)
func fingerprintBinding(offerSDP, answerSDP string) ([]byte, error) {
	fo, fa := sdpFingerprint(offerSDP), sdpFingerprint(answerSDP)
	if fo == "" || fa == "" {
		return nil, errors.New("webrtc: SDP without a DTLS fingerprint")
	}
	h := sha256.Sum256([]byte("halyard/webrtc/v1\n" + fo + "\n" + fa))
	return h[:], nil
}

// sdpFingerprint returns the first a=fingerprint value ("sha-256 AB:CD:..."),
// with the hash name lower-cased and the hex upper-cased.
func sdpFingerprint(sdp string) string {
	for _, line := range strings.Split(sdp, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "a=fingerprint:"); ok {
			alg, hex, _ := strings.Cut(strings.TrimSpace(v), " ")
			return strings.ToLower(alg) + " " + strings.ToUpper(hex)
		}
	}
	return ""
}

// Listen accepts data channels opened by other devices. addr is ignored.
func (w *WebRTCTransport) Listen(ctx context.Context, _ string) (net.Listener, error) {
	w.start()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ln != nil {
		return nil, errors.New("webrtc: already listening")
	}
	w.ln = &dcListener{w: w, conns: make(chan net.Conn), done: make(chan struct{})}
	return w.ln, nil
}

type dcListener struct {
	w     *WebRTCTransport
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *dcListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *dcListener) Close() error {
	l.once.Do(func() {
		close(l.done)
		l.w.mu.Lock()
		l.w.ln = nil
		l.w.mu.Unlock()
	})
	return nil
}

func (l *dcListener) Addr() net.Addr { return webrtcAddr(TransportWebRTC) }

type webrtcAddr string

func (a webrtcAddr) Network() string { return TransportWebRTC }
func (a webrtcAddr) String() string  { return string(a) }

// dcConn is a byte stream over a detached data channel: writes are split
// into messages, reads buffer a message across calls.
type dcConn struct {
	pc      *webrtc.PeerConnection
	dc      *webrtc.DataChannel
	rw      datachannel.ReadWriteCloserDeadliner
	binding []byte
	low     chan struct{}

	rmu  sync.Mutex
	rbuf []byte // unread rest of the last message
	wmu  sync.Mutex
	once sync.Once
}

func (c *dcConn) Read(p []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if len(c.rbuf) == 0 {
		buf := make([]byte, dcMessage)
		n, err := c.rw.Read(buf)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, io.EOF
			}
			return 0, err
		}
		c.rbuf = buf[:n]
	}
	n := copy(p, c.rbuf)
	c.rbuf = c.rbuf[n:]
	return n, nil
}

func (c *dcConn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	written := 0
	for len(p) > 0 {
		for c.dc.BufferedAmount() > dcHigh {
			if st := c.pc.ConnectionState(); st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
				return written, net.ErrClosed
			}
			select {
			case <-c.low:
			case <-time.After(100 * time.Millisecond): // the low event can race the check
			}
		}
		n := min(len(p), dcMessage)
		if _, err := c.rw.Write(p[:n]); err != nil {
			return written, err
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

// Close waits (at most 3 s) until queued data has been acknowledged, closes
// the write side (an SCTP stream reset: the peer reads EOF), reads until the
// peer closes its side too (at most 3 s; a peer closes only after reading
// what it needed), and only then closes the peer connection: closing it at
// once would drop data still in flight.
func (c *dcConn) Close() error {
	c.once.Do(func() {
		deadline := time.Now().Add(3 * time.Second)
		for c.dc.BufferedAmount() > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		c.rw.Close()
		c.rw.SetReadDeadline(time.Now().Add(3 * time.Second))
		c.rmu.Lock()
		buf := make([]byte, dcMessage)
		for {
			if _, err := c.rw.Read(buf); err != nil {
				break
			}
		}
		c.rmu.Unlock()
		c.pc.Close()
	})
	return nil
}

func (c *dcConn) LocalAddr() net.Addr  { return webrtcAddr("local") }
func (c *dcConn) RemoteAddr() net.Addr { return webrtcAddr("peer") }

func (c *dcConn) SetDeadline(t time.Time) error {
	if err := c.rw.SetReadDeadline(t); err != nil {
		return err
	}
	return c.rw.SetWriteDeadline(t)
}
func (c *dcConn) SetReadDeadline(t time.Time) error  { return c.rw.SetReadDeadline(t) }
func (c *dcConn) SetWriteDeadline(t time.Time) error { return c.rw.SetWriteDeadline(t) }

// ChannelBinding implements secure.ChannelBinder.
func (c *dcConn) ChannelBinding() ([]byte, error) { return c.binding, nil }

var _ net.Conn = (*dcConn)(nil)
