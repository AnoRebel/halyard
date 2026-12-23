package hub

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/units"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// Store-and-forward drops: a device reserves a drop over the control
// channel, uploads it with the tus 1.0.0 core protocol (HEAD for the offset,
// PATCH to append), and anyone with its ID downloads it with GET (Range
// supported) once complete. Drops are ciphertext; the server never has keys.

const (
	dropTTLDefault = 7 * 24 * time.Hour
	dropTTLMin     = time.Minute
	tusVersion     = "1.0.0"
	uploadBlock    = 1 << 20
)

func (h *Hub) dropPath(id string) string { return filepath.Join(h.cfg.DataDir, "drops", id) }

func dropURL(wsBase, id string) string {
	return "http" + strings.TrimPrefix(wsBase, "ws") + "/v1/drops/" + id
}

func tokenHash(t string) []byte { s := sha256.Sum256([]byte(t)); return s[:] }

func (h *Hub) createDrop(ctx context.Context, d *device, m *proto.DropCreate) proto.Message {
	q := h.Quota()
	switch {
	case m.Size <= 0:
		return errMsg(proto.CodeBadRequest, "size must be positive")
	case len(m.Recipient) > 128:
		return errMsg(proto.CodeBadRequest, "recipient is not a device ID")
	case q.SessionBytes > 0 && m.Size > int64(q.SessionBytes):
		return errMsg(proto.CodeQuota, "drops on this server are at most "+units.Format(int64(q.SessionBytes)))
	}
	if err := h.checkDay(ctx, d.id, d.via.ip); err != nil {
		return h.storeErr(err)
	}
	ttl := dropTTLDefault
	if m.TTLSeconds > 0 {
		ttl = max(time.Duration(m.TTLSeconds)*time.Second, dropTTLMin)
	}
	if q.DropTTL > 0 {
		ttl = min(ttl, time.Duration(q.DropTTL))
	}
	token := random()
	drop := store.Drop{ID: random(), Sender: d.usageID(), Recipient: m.Recipient, Size: m.Size,
		TokenHash: tokenHash(token), Expires: h.now().Add(ttl).UTC().Truncate(time.Second)}
	h.dropMu.Lock() // the storage check and the reservation are one step
	defer h.dropMu.Unlock()
	if q.DropStorage > 0 {
		used, err := h.store.DropBytes(ctx)
		if err != nil {
			return h.storeErr(err)
		}
		if used+m.Size > int64(q.DropStorage) {
			return errMsg(proto.CodeQuota, "this server's drop storage is full; try a smaller drop or later")
		}
	}
	if err := os.MkdirAll(filepath.Dir(h.dropPath(drop.ID)), 0o700); err != nil {
		return h.storeErr(err)
	}
	if err := os.WriteFile(h.dropPath(drop.ID), nil, 0o600); err != nil {
		return h.storeErr(err)
	}
	if err := h.store.CreateDrop(ctx, drop); err != nil {
		os.Remove(h.dropPath(drop.ID))
		return h.storeErr(err)
	}
	return &proto.DropCreated{ID: drop.ID, URL: dropURL(d.via.wsBase, drop.ID), Token: token, Expires: drop.Expires}
}

func (h *Hub) listDrops(ctx context.Context, d *device) proto.Message {
	ds, err := h.store.DropsFor(ctx, d.id)
	if err != nil {
		return h.storeErr(err)
	}
	out := &proto.Drops{Drops: []proto.DropInfo{}}
	for _, x := range ds {
		if h.now().Before(x.Expires) {
			out.Drops = append(out.Drops, proto.DropInfo{ID: x.ID, URL: dropURL(d.via.wsBase, x.ID), From: x.Sender, Size: x.Size, Expires: x.Expires})
		}
	}
	return out
}

func (h *Hub) deleteDrop(ctx context.Context, d *device, id string) proto.Message {
	x, ok, err := h.store.GetDrop(ctx, id)
	if err != nil {
		return h.storeErr(err)
	}
	if !ok || (d.id != x.Sender && d.id != x.Recipient) {
		return errMsg(proto.CodeNotFound, "no such drop")
	}
	if err := h.removeDrop(ctx, id); err != nil {
		return h.storeErr(err)
	}
	return &proto.DropDeleted{ID: id}
}

func (h *Hub) removeDrop(ctx context.Context, id string) error {
	if err := os.Remove(h.dropPath(id)); errors.Is(err, os.ErrNotExist) {
		h.removePluginDrop(ctx, id)
	} else if err != nil {
		return err
	}
	return h.store.DeleteDrop(ctx, id)
}

// expireDrops deletes drops past their time (uploaded or not).
func (h *Hub) expireDrops(ctx context.Context) {
	ds, err := h.store.ExpiredDrops(ctx, h.now())
	if err != nil {
		h.log.Error("listing expired drops", "err", err)
		return
	}
	for _, d := range ds {
		if err := h.removeDrop(ctx, d.ID); err != nil {
			h.log.Error("deleting expired drop", "err", err)
		}
	}
}

func (h *Hub) storeErr(err error) *proto.Error {
	if q, ok := err.(quotaError); ok {
		return errMsg(proto.CodeQuota, q.msg)
	}
	h.log.Error("drops", "err", err)
	return errMsg(proto.CodeInternal, "server error")
}

// liveDrop returns the drop named in the URL if it exists and has not
// expired; for uploads the bearer token must match.
func (h *Hub) liveDrop(w http.ResponseWriter, r *http.Request, upload bool) (store.Drop, bool) {
	if !h.allowConnect(w, r) {
		return store.Drop{}, false
	}
	d, ok, err := h.store.GetDrop(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return d, false
	}
	if !ok || !h.now().Before(d.Expires) {
		http.Error(w, "no such drop", http.StatusNotFound)
		return d, false
	}
	if upload {
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare(tokenHash(tok), d.TokenHash) != 1 {
			http.Error(w, "upload token required", http.StatusUnauthorized)
			return d, false
		}
		w.Header().Set("Tus-Resumable", tusVersion)
		w.Header().Set("Cache-Control", "no-store")
	}
	return d, true
}

func (h *Hub) dropHead(w http.ResponseWriter, r *http.Request) {
	d, ok := h.liveDrop(w, r, true)
	if !ok {
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(d.Received, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(d.Size, 10))
	w.WriteHeader(http.StatusOK)
}

func (h *Hub) dropPatch(w http.ResponseWriter, r *http.Request) {
	d, ok := h.liveDrop(w, r, true)
	if !ok {
		return
	}
	switch {
	case r.Header.Get("Tus-Resumable") != tusVersion:
		w.Header().Set("Tus-Version", tusVersion)
		http.Error(w, "Tus-Resumable 1.0.0 required", http.StatusPreconditionFailed)
		return
	case r.Header.Get("Content-Type") != "application/offset+octet-stream":
		http.Error(w, "Content-Type must be application/offset+octet-stream", http.StatusUnsupportedMediaType)
		return
	case r.Header.Get("Upload-Offset") != strconv.FormatInt(d.Received, 10):
		w.Header().Set("Upload-Offset", strconv.FormatInt(d.Received, 10))
		http.Error(w, "Upload-Offset does not match; HEAD for the current offset", http.StatusConflict)
		return
	}
	h.mu.Lock()
	busy := h.uploading[d.ID]
	if !busy {
		h.uploading[d.ID] = true
	}
	h.mu.Unlock()
	if busy {
		http.Error(w, "another upload to this drop is running", http.StatusConflict)
		return
	}
	defer func() { h.mu.Lock(); delete(h.uploading, d.ID); h.mu.Unlock() }()

	f, err := os.OpenFile(h.dropPath(d.ID), os.O_WRONLY, 0)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	ip := h.clientIP(r)
	body := io.LimitReader(r.Body, d.Size-d.Received+1) // one byte more detects an overflow
	buf := make([]byte, uploadBlock)
	got, failed := d.Received, error(nil)
	for {
		n, rerr := io.ReadFull(body, buf)
		if got+int64(n) > d.Size {
			failed = errors.New("body is longer than the drop's size")
			n = int(d.Size - got)
		}
		if n > 0 {
			if err := h.chargeDay(r.Context(), d.Sender, ip, n); err != nil {
				failed = err
				break
			}
			if _, err := f.WriteAt(buf[:n], got); err != nil {
				failed = err
				break
			}
			got += int64(n)
		}
		if failed != nil || rerr != nil {
			break // EOF, or the client went away: keep what arrived
		}
	}
	err = f.Sync()
	if err == nil {
		err = h.store.SetReceived(context.WithoutCancel(r.Context()), d.ID, got)
	}
	switch {
	case err != nil: // nothing new is durable: the stored offset stands
		failed, got = err, d.Received
	case got == d.Size:
		h.countSession("drop", "e2e", "stored", d.Size, 0, d.Sender == "")
		f.Close()
		h.offloadDrop(context.WithoutCancel(r.Context()), d.ID, d.Size)
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(got, 10))
	switch q, isQuota := failed.(quotaError); {
	case isQuota:
		h.countSession("drop", "e2e", "limit", got, 0, d.Sender == "")
		http.Error(w, q.Error(), http.StatusForbidden)
	case failed != nil && strings.HasPrefix(failed.Error(), "body is longer"):
		http.Error(w, failed.Error(), http.StatusRequestEntityTooLarge)
	case failed != nil:
		http.Error(w, "server error", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Hub) dropGet(w http.ResponseWriter, r *http.Request) {
	d, ok := h.liveDrop(w, r, false)
	if !ok {
		return
	}
	if !d.Complete() {
		http.Error(w, "this drop is still being uploaded", http.StatusConflict)
		return
	}
	if q := h.Quota(); q.DayBytes > 0 || q.Bandwidth > 0 {
		ip := h.clientIP(r)
		if err := h.checkDay(r.Context(), "", ip); err != nil {
			if q, ok := err.(quotaError); ok {
				http.Error(w, q.Error(), http.StatusForbidden)
			} else {
				http.Error(w, "server error", http.StatusInternalServerError)
			}
			return
		}
		h.mu.Lock()
		bw := h.dropBandwidthLocked(ip, d.ID)
		h.mu.Unlock()
		mw := &meteredWriter{ResponseWriter: w, h: h, ctx: r.Context(), ip: ip, drop: d.ID, bw: bw}
		defer func() {
			if err := mw.charge(); err != nil {
				h.log.Warn("charging a drop download", "err", err)
			}
		}()
		w = mw
	}
	f, err := os.Open(h.dropPath(d.ID))
	if errors.Is(err, os.ErrNotExist) {
		h.servePluginDrop(w, r, d.ID, d.Size) // handed to the storage plugin
		return
	}
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// meteredWriter charges a drop download's bytes to the downloader's
// address (day_bytes) and holds it to the bandwidth limit.
type meteredWriter struct {
	http.ResponseWriter
	h       *Hub
	ctx     context.Context
	ip      string
	drop    string
	bw      *rate.Limiter // nil: unlimited
	pending int           // bytes sent but not charged yet
}

func (m *meteredWriter) Write(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		k := min(len(b), uploadBlock) // within the limiter's burst
		if m.bw != nil {
			if err := m.bw.WaitN(m.ctx, k); err != nil {
				return n, err
			}
		}
		w, err := m.ResponseWriter.Write(b[:k])
		n += w
		m.pending += w // only what was sent is charged
		if err != nil {
			return n, err
		}
		if m.pending >= uploadBlock {
			if err := m.charge(); err != nil {
				return n, err
			}
		}
		b = b[k:]
	}
	return n, nil
}

// charge adds what was sent to the day's usage, a block at a time.
func (m *meteredWriter) charge() error {
	n := m.pending
	m.pending = 0
	if n == 0 {
		return nil
	}
	if m.bw != nil { // a running download keeps its shared rate from expiring
		m.h.mu.Lock()
		m.h.dropBandwidthLocked(m.ip, m.drop)
		m.h.mu.Unlock()
	}
	err := m.h.chargeDay(context.WithoutCancel(m.ctx), "", m.ip, n)
	if _, over := err.(quotaError); err != nil && !over {
		m.pending += n // not recorded (the database failed): the final charge tries again
	}
	return err
}
