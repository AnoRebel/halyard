package engine

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// measure/1: latency and speed tests between paired devices, over any
// transport. A test is a secured handshake whose session ID starts with
// measurePrefix, then wire frames (see the developer guide's protocol page).
const (
	measurePrefix  = "measure/1:"
	measurePings   = 10               // per latency test
	maxPings       = 20               // a responder answers at most this many per stream
	BurstMaxBytes  = 32 << 20         // a speed burst's cap
	BurstMaxTime   = 3 * time.Second  // and its time cap
	burstInterval  = 30 * time.Second // one burst per peer and connection
	burstFrame     = 256 << 10
	measureTimeout = 15 * time.Second // a whole test, either side
)

// Measurement is one connection's latency and, when asked for, speed.
type Measurement struct {
	Path      string    `json:"path"`                // transport the test ran over
	LatencyMs float64   `json:"latencyMs,omitempty"` // median round trip
	SpreadMs  float64   `json:"spreadMs,omitempty"`  // p90 − p10
	Bytes     int64     `json:"bytes,omitempty"`     // speed test: bytes the peer received
	Ms        int64     `json:"ms,omitempty"`        // in this many milliseconds (peer's clock)
	BytesPerS float64   `json:"bytesPerSecond,omitempty"`
	At        time.Time `json:"at"`
}

// RefusedError is a responder's refusal: not_paired, or rate_limited with
// the time to wait.
type RefusedError struct {
	Reason     string
	RetryAfter time.Duration
}

func (e *RefusedError) Error() string {
	if e.Reason == "rate_limited" {
		return fmt.Sprintf("the peer allows one speed test every %s: try again in %s", burstInterval, e.RetryAfter.Round(time.Second))
	}
	return "the peer refused the test: " + strings.ReplaceAll(e.Reason, "_", " ")
}

type (
	mPing struct {
		Seq int `json:"seq"`
	}
	mBurst struct {
		MaxBytes int64 `json:"max_bytes"`
		MaxMs    int64 `json:"max_ms"`
		// Connection names the tester's connection (a source, punched or
		// relay); the rate limit is per peer and connection.
		Connection string `json:"connection,omitempty"`
	}
	mResult struct {
		Bytes int64 `json:"bytes"`
		Ms    int64 `json:"ms"`
	}
	mRefused struct {
		Reason       string `json:"reason"`
		RetryAfterMs int64  `json:"retry_after_ms,omitempty"`
	}
)

// burstLimit remembers each peer and connection's last speed burst.
// ponytail: unbounded map keyed by paired peer and transport: a handful of
// entries per device.
type burstLimit struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// take reports how long key must wait, or 0 and records the burst.
func (b *burstLimit) take(key string, now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t, ok := b.last[key]; ok && now.Sub(t) < burstInterval {
		return burstInterval - now.Sub(t)
	}
	if b.last == nil {
		b.last = map[string]time.Time{}
	}
	b.last[key] = now
	return 0
}

func isMeasure(sid []byte) bool { return strings.HasPrefix(string(sid), measurePrefix) }

// pairedKey reports whether key belongs to a saved pairing (a one-shot code
// peer is trusted for its transfer only, and doesn't count).
func (e *Engine) pairedKey(key ed25519.PublicKey) bool {
	ps, _ := e.peers.List()
	return slices.ContainsFunc(ps, func(p peers.Peer) bool { return p.Key.Equal(key) })
}

// answerMeasure runs the responder's side on a secured connection. paired
// says whether the tester is a paired device; path names the connection.
func (e *Engine) answerMeasure(conn net.Conn, peerID string, paired bool, path string) {
	conn.SetDeadline(time.Now().Add(measureTimeout))
	w := wire.New(conn)
	if !paired {
		w.Send("refused", mRefused{Reason: "not_paired"})
		return
	}
	pings := 0
	for {
		f, err := w.Recv()
		if err != nil {
			return
		}
		switch f.Kind {
		case "ping":
			var p mPing
			if pings++; pings > maxPings || f.Decode(&p) != nil || w.Send("pong", p) != nil {
				return
			}
		case "burst":
			var b mBurst
			if f.Decode(&b) != nil {
				return
			}
			conn := path // the listener's transport when the tester doesn't say
			if slices.Contains(KnownSources, b.Connection) || b.Connection == ConnPunched || b.Connection == ConnRelay {
				conn = b.Connection
			}
			if wait := e.bursts.take(peerID+"/"+conn, time.Now()); wait > 0 {
				w.Send("refused", mRefused{Reason: "rate_limited", RetryAfterMs: wait.Milliseconds()})
				continue
			}
			if w.Send("burst_ok", struct{}{}) != nil {
				return
			}
			res, err := receiveBurst(w, min(b.MaxBytes, BurstMaxBytes), min(time.Duration(b.MaxMs)*time.Millisecond, BurstMaxTime))
			if err != nil || w.Send("burst_result", res) != nil {
				return
			}
		default:
			return
		}
	}
}

// receiveBurst counts data frames until burst_end, timed from the first.
// Past the caps (with a little slack for frames in flight) it stops
// reading: the tester went over what it asked for.
func receiveBurst(w *wire.Conn, maxBytes int64, maxTime time.Duration) (mResult, error) {
	var n int64
	var start time.Time
	for {
		f, err := w.Recv()
		if err != nil {
			return mResult{}, err
		}
		switch {
		case f.Chunk != nil:
			if start.IsZero() {
				start = time.Now()
			}
			n += int64(len(f.Chunk.Payload))
			if n > maxBytes+burstFrame || time.Since(start) > maxTime+time.Second {
				return mResult{}, errors.New("measure: burst over its caps")
			}
		case f.Kind == "burst_end":
			ms := int64(0)
			if !start.IsZero() {
				ms = max(1, time.Since(start).Milliseconds())
			}
			return mResult{Bytes: n, Ms: ms}, nil
		default:
			return mResult{}, errors.New("measure: unexpected frame in a burst")
		}
	}
}

// MeasureAddr tests the paired peer at addr: latency, and speed when speed
// is set. It dials that address only.
func (e *Engine) MeasureAddr(ctx context.Context, peerID, addr string, speed bool) (Measurement, error) {
	return e.measureAddr(ctx, peerID, addr, "", speed)
}

func (e *Engine) measureAddr(ctx context.Context, peerID, addr, connection string, speed bool) (Measurement, error) {
	p, err := e.peers.Find(peerID)
	if err != nil {
		return Measurement{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, measureTimeout)
	defer cancel()
	conn, tr, err := e.dial(ctx, addr, secure.ModeE2E)
	if err != nil {
		return Measurement{}, err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	return measureConn(conn, e, ed25519.PublicKey(p.Key), tr.Name(), connection, speed)
}

func measureConn(conn net.Conn, e *Engine, key ed25519.PublicKey, path, connection string, speed bool) (Measurement, error) {
	sid := make([]byte, 16)
	rand.Read(sid)
	if _, err := secure.Initiate(conn, e.id, []byte(measurePrefix+hex.EncodeToString(sid)), key); err != nil {
		return Measurement{}, err
	}
	w := wire.New(conn)
	m := Measurement{Path: path, At: time.Now()}
	rtts := make([]float64, 0, measurePings)
	for i := range measurePings {
		t := time.Now()
		if err := w.Send("ping", mPing{Seq: i}); err != nil {
			return m, err
		}
		f, err := w.Recv()
		if err != nil {
			return m, err
		}
		if err := refusal(f); err != nil {
			return m, err
		}
		var p mPing
		if f.Kind != "pong" || f.Decode(&p) != nil || p.Seq != i {
			return m, errors.New("measure: unexpected reply")
		}
		rtts = append(rtts, float64(time.Since(t).Microseconds())/1000)
	}
	slices.Sort(rtts)
	m.LatencyMs = rtts[len(rtts)/2]
	m.SpreadMs = rtts[len(rtts)*9/10] - rtts[len(rtts)/10]
	if !speed {
		return m, nil
	}
	if err := w.Send("burst", mBurst{MaxBytes: BurstMaxBytes, MaxMs: BurstMaxTime.Milliseconds(), Connection: connection}); err != nil {
		return m, err
	}
	f, err := w.Recv()
	if err != nil {
		return m, err
	}
	if err := refusal(f); err != nil {
		return m, err
	}
	if f.Kind != "burst_ok" {
		return m, errors.New("measure: unexpected reply")
	}
	data := make([]byte, burstFrame)
	rand.Read(data) // random: nothing on the path can compress it
	var sent int64
	for start := time.Now(); sent < BurstMaxBytes && time.Since(start) < BurstMaxTime; sent += burstFrame {
		if err := w.SendChunk(wire.Chunk{Index: uint64(sent / burstFrame), Payload: data}); err != nil {
			return m, err
		}
	}
	if err := w.Send("burst_end", struct{}{}); err != nil {
		return m, err
	}
	if f, err = w.Recv(); err != nil {
		return m, err
	}
	var r mResult
	if f.Kind != "burst_result" || f.Decode(&r) != nil {
		return m, errors.New("measure: unexpected reply")
	}
	m.Bytes, m.Ms = r.Bytes, r.Ms
	if r.Ms > 0 {
		m.BytesPerS = float64(r.Bytes) / (float64(r.Ms) / 1000)
	}
	return m, nil
}

func refusal(f wire.Frame) error {
	if f.Kind != "refused" {
		return nil
	}
	var r mRefused
	f.Decode(&r)
	return &RefusedError{Reason: r.Reason, RetryAfter: time.Duration(r.RetryAfterMs) * time.Millisecond}
}
