package hub

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// Quotas (config.Quota; 0 = unlimited). Bytes are charged to the device and
// the IP address that sent them, per UTC day; keys are free to make, so the
// IP limit is what bounds an anonymous user.

// ipIdle is how long an unused per-IP rate limiter is kept.
const ipIdle = 10 * time.Minute

// tooManyMissesLocked: ip has used up its unknown ticket, code or stream
// lookups for now (redeemMissesPerMinute), so it can't find them by trying.
func (h *Hub) tooManyMissesLocked(ip string) bool {
	m := h.misses[ip]
	return m != nil && m.lim.Tokens() < 1
}

// missLocked counts one unknown lookup by ip.
func (h *Hub) missLocked(ip string) {
	m := h.misses[ip]
	if m == nil {
		m = &ipLimit{lim: perMinute(redeemMissesPerMinute)}
		h.misses[ip] = m
	}
	m.used = h.now()
	m.lim.Allow()
}

// dropBandwidthLocked is the rate shared by every request ip makes for drop
// id, so parallel range requests don't each get the full bandwidth.
func (h *Hub) dropBandwidthLocked(ip, id string) *rate.Limiter {
	k := ip + "\x00" + id
	l := h.dropBW[k]
	if l == nil {
		bw := h.bandwidth()
		if bw == nil {
			return nil
		}
		l = &ipLimit{lim: bw}
		h.dropBW[k] = l
	}
	l.used = h.now()
	return l.lim
}

type ipLimit struct {
	lim  *rate.Limiter
	used time.Time
}

// quotaError is a limit that was reached; its text is shown to the user.
type quotaError struct{ msg string }

func (e quotaError) Error() string { return "quota_exceeded: " + e.msg }

func quotaErr(format string, a ...any) error { return quotaError{fmt.Sprintf(format, a...)} }

// clientIP is the address a request came from.
func (h *Hub) clientIP(r *http.Request) string {
	if h.cfg.TrustForwardedFor {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// perMinute returns a limiter for n requests per minute (nil: unlimited).
func perMinute(n int) *rate.Limiter {
	if n <= 0 {
		return nil
	}
	return rate.NewLimiter(rate.Every(time.Minute/time.Duration(n)), n)
}

// allowRequest applies the per-device and per-IP request rate.
func (h *Hub) allowRequest(d *device) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if d.limit != nil && !d.limit.Allow() {
		return false
	}
	return h.allowIPLocked(d.via.ip)
}

func (h *Hub) allowIPLocked(ip string) bool {
	n := h.Quota().RequestsPerMinute
	if n <= 0 {
		return true
	}
	l := h.ips[ip]
	if l == nil {
		l = &ipLimit{lim: perMinute(n)}
		h.ips[ip] = l
	}
	l.used = h.now()
	return l.lim.Allow()
}

func (h *Hub) rateLimited() *proto.Error {
	return errMsg(proto.CodeRateLimited, fmt.Sprintf("too many requests; this server allows %d per minute", h.Quota().RequestsPerMinute))
}

// checkConcurrentLocked refuses a relay over the concurrency limit. Relays
// are counted by device ID, so they still count after a reconnect.
func (h *Hub) checkConcurrentLocked(d *device) error {
	n := h.Quota().ConcurrentRelays
	if n <= 0 {
		return nil
	}
	sides := 0 // two per relay
	for _, r := range h.relays {
		if r.opener == d.id {
			sides++
		}
	}
	if sides/2 >= n {
		return quotaErr("at most %d relays at once on this server", n)
	}
	return nil
}

// checkDay refuses a relay or drop for a device or IP over its daily bytes.
func (h *Hub) checkDay(ctx context.Context, dev, ip string) error {
	q := h.Quota()
	if q.DayBytes > 0 {
		day := store.Day(h.now())
		for _, s := range []string{"device:" + dev, "ip:" + ip} {
			n, err := h.store.Usage(ctx, day, s)
			if err != nil {
				return err
			}
			if n >= int64(q.DayBytes) {
				return quotaErr("daily relay limit of %s reached; it resets at 00:00 UTC", units.Format(int64(q.DayBytes)))
			}
		}
	}
	return nil
}

// charge accounts n bytes a relay side sent, then waits for bandwidth.
func (h *Hub) charge(ctx context.Context, me *relaySide, n int) error {
	q := h.Quota()
	if used := me.used.Add(int64(n)); q.SessionBytes > 0 && used > int64(q.SessionBytes) { // counted always: statistics
		return quotaErr("this relay reached the per-session limit of %s", units.Format(int64(q.SessionBytes)))
	}
	if err := h.chargeDay(ctx, me.dev, me.ip, n); err != nil {
		return err
	}
	if me.bw != nil {
		return me.bw.WaitN(ctx, n)
	}
	return nil
}

// chargeDay adds n bytes to a device's and an IP's daily usage.
func (h *Hub) chargeDay(ctx context.Context, dev, ip string, n int) error {
	q := h.Quota()
	if q.DayBytes <= 0 {
		return nil
	}
	day := store.Day(h.now())
	// ponytail: one SQLite write per frame or upload block (≤ 1 MiB); batch if busy
	subjects := []string{"ip:" + ip}
	if dev != "" { // anonymous devices are charged by IP only
		subjects = append(subjects, "device:"+dev)
	}
	for _, s := range subjects {
		total, err := h.store.AddUsage(ctx, day, s, int64(n))
		if err != nil {
			return err
		}
		if total > int64(q.DayBytes) {
			return quotaErr("daily relay limit of %s reached; it resets at 00:00 UTC", units.Format(int64(q.DayBytes)))
		}
	}
	return nil
}

// bandwidth returns a per-side limiter (nil: unlimited); the burst holds a
// whole frame.
func (h *Hub) bandwidth() *rate.Limiter {
	b := int(h.Quota().Bandwidth)
	if b <= 0 {
		return nil
	}
	return rate.NewLimiter(rate.Limit(b), max(b, proto.MaxRelayFrame))
}
