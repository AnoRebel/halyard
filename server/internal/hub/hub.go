// Package hub is the rendezvous and signaling service of halyard-server
// (protocol: core/pkg/proto). It knows devices by ID and forwards signals
// between them; it never reads or logs signal data or relayed bytes.
package hub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"

	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// Ticket lifetimes: default, and the bounds a request is clamped to.
const (
	ticketTTL    = 10 * time.Minute
	ticketTTLMin = time.Minute
	ticketTTLMax = time.Hour
)

// redeemMissesPerMinute is how many unknown tickets or codes one client
// address may try per minute, so open codes can't be found by trying them all.
const redeemMissesPerMinute = 10

// authTimeout bounds the challenge/auth exchange.
const authTimeout = 10 * time.Second

// Hub holds connected devices, tickets, and relays.
type Hub struct {
	cfg   config.Config
	store *store.Store
	log   *slog.Logger
	now   func() time.Time

	mu      sync.Mutex
	devices map[string]*device // by device ID, while connected
	tickets map[string]ticket
	relays  map[string]*relaySide // by join token
	streams map[string]*stream    // HTTP-only mode, by ID
	ips     map[string]*ipLimit   // request rate per client IP
	misses  map[string]*ipLimit   // failed ticket redemptions and stream lookups per client IP
	dropBW  map[string]*ipLimit   // drop download rate per client IP and drop, shared by its requests

	dropMu    sync.Mutex      // drop storage check + reservation
	uploading map[string]bool // drop IDs with a PATCH running (under mu)

	quota     atomic.Pointer[config.Quota] // changed at run time by admins
	retention atomic.Int64                 // days of usage counters kept; 0 = forever

	plugins  *plugin.Manager // nil: no plugins
	statsMu  sync.Mutex
	statsSet StatsSettings  // stats.go
	statQ    [][]statWrite  // each session's counters, waiting to be written (under statsMu)
	statBusy bool           // a goroutine is writing statQ (under statsMu)
	statDone bool           // Close has started: nothing more is queued (under statsMu)
	statWarn bool           // the "shutting down" drop was logged once (under statsMu)
	statWG   sync.WaitGroup // the writing goroutine, waited for by Close
	statCtx  context.Context
	statStop context.CancelFunc // Close gave up on the database: the writer stops
	addStat  func(ctx context.Context, day, path, mode, result string, n int64) error
	metrics  metrics
}

// via is how a device reached the server, for the addresses it is given.
type via struct {
	wsBase string // ws(s)://host
	stun   string // host:port, or ""
	ip     string // client address
}

type device struct {
	id        string
	key       ed25519.PublicKey
	conn      frameConn
	via       via
	endpoints []string
	accepts   []string      // transports it accepts (Register.Transports)
	limit     *rate.Limiter // requests per minute; nil = unlimited
	anon      bool          // proto.Auth.Anonymous: never logged or stored
}

// logID names d in logs: anonymous devices are not named.
func (d *device) logID() string {
	if d.anon {
		return "anonymous"
	}
	return d.id
}

// usageID is the device d's bytes are charged to; anonymous devices are
// charged by IP address only.
func (d *device) usageID() string {
	if d.anon {
		return ""
	}
	return d.id
}

type ticket struct {
	device  string
	expires time.Time
	code    bool // a one-shot code slot: removed when its device disconnects
}

// New returns a hub.
func New(cfg config.Config, st *store.Store, log *slog.Logger) *Hub {
	h := &Hub{cfg: cfg, store: st, log: log, now: time.Now,
		devices: map[string]*device{}, tickets: map[string]ticket{}, relays: map[string]*relaySide{}, streams: map[string]*stream{}, ips: map[string]*ipLimit{}, misses: map[string]*ipLimit{}, dropBW: map[string]*ipLimit{}, uploading: map[string]bool{}}
	h.quota.Store(&cfg.Quota)
	h.statCtx, h.statStop = context.WithCancel(context.Background())
	h.addStat = st.AddStat
	h.statsSet = StatsSettings{Enabled: cfg.Stats.Enabled, IncludeAnonymous: cfg.Stats.IncludeAnonymous}
	h.retention.Store(int64(cfg.UsageRetentionDays))
	if h.metricsOn() {
		if err := h.loadMetrics(context.Background()); err != nil {
			log.Error("loading the metrics' totals", "err", err)
		}
	}
	return h
}

// Quota returns the limits in force.
func (h *Hub) Quota() config.Quota { return *h.quota.Load() }

// SetQuota changes the limits in force (until restart). Open relays keep
// their bandwidth; request rates restart.
func (h *Hub) SetQuota(q config.Quota) {
	h.quota.Store(&q)
	h.mu.Lock()
	h.ips = map[string]*ipLimit{}
	h.dropBW = map[string]*ipLimit{}
	for _, d := range h.devices {
		d.limit = perMinute(q.RequestsPerMinute)
	}
	h.mu.Unlock()
}

// Retention returns how many days of usage counters are kept (0: all).
func (h *Hub) Retention() int { return int(h.retention.Load()) }

// SetRetention changes it (until restart).
func (h *Hub) SetRetention(days int) { h.retention.Store(int64(days)) }

// Prune deletes usage counters older than the retention.
func (h *Hub) Prune(ctx context.Context) error {
	days := h.Retention()
	if days <= 0 {
		return nil
	}
	return h.store.PruneUsage(ctx, store.Day(h.now().AddDate(0, 0, -days)))
}

// Kick disconnects a device and ends its relays, telling it why.
func (h *Hub) Kick(id, reason string) {
	h.mu.Lock()
	d := h.devices[id]
	for k, r := range h.relays {
		if r.dev == id {
			h.dropRelayLocked(k, r, reason)
		}
	}
	h.mu.Unlock()
	if d != nil {
		d.conn.Close(reason) // outside h.mu: an HTTP stream's Close takes it
	}
}

// Register adds the hub's routes to mux.
func (h *Hub) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/ws", h.serveWS)
	mux.HandleFunc("GET /v1/relay", h.serveRelay)
	mux.HandleFunc("POST /v1/http/ws", h.serveHTTPControl)
	mux.HandleFunc("POST /v1/http/relay", h.serveHTTPRelay)
	mux.HandleFunc("POST /v1/http/s/{id}", h.streamPost)
	mux.HandleFunc("GET /v1/http/s/{id}", h.streamGet)
	mux.HandleFunc("DELETE /v1/http/s/{id}", h.streamDelete)
	mux.HandleFunc("HEAD /v1/drops/{id}", h.dropHead)
	mux.HandleFunc("PATCH /v1/drops/{id}", h.dropPatch)
	mux.HandleFunc("GET /v1/drops/{id}", h.dropGet)
}

// Run removes expired tickets and unjoined relays until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	h.Prune(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.Expire()
			h.expireDrops(ctx)
		case <-prune.C:
			if err := h.Prune(ctx); err != nil {
				h.log.Error("pruning usage counters", "err", err)
			}
		}
	}
}

// Expire removes expired tickets and relays nobody joined in time.
func (h *Hub) Expire() {
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, t := range h.tickets {
		if now.After(t.expires) {
			delete(h.tickets, k)
		}
	}
	for k, r := range h.relays {
		ttl := time.Duration(h.Quota().RelayTTL)
		switch {
		case !r.joined && now.After(r.joinBy):
			h.dropRelayLocked(k, r, "")
		case ttl > 0 && now.Sub(r.opened) > ttl:
			h.dropRelayLocked(k, r, quotaErr("relay time limit of %s reached", ttl).Error())
		}
	}
	h.expireStreamsLocked(now)
	for _, m := range []map[string]*ipLimit{h.ips, h.misses, h.dropBW} {
		for ip, l := range m {
			if now.Sub(l.used) > ipIdle {
				delete(m, ip)
			}
		}
	}
}

// Close disconnects every device.
func (h *Hub) Close() {
	h.mu.Lock()
	conns := make([]frameConn, 0, len(h.devices))
	for _, d := range h.devices {
		conns = append(conns, d.conn)
	}
	for _, s := range h.streams {
		s.closeLocked()
	}
	h.mu.Unlock()
	// Outside h.mu: a device connected over HTTP is a stream, whose Close takes h.mu.
	for _, c := range conns {
		c.Close("server shutting down")
	}
	h.statsMu.Lock()
	h.statDone = true // no writer starts after this, so Wait can't miss one
	h.statsMu.Unlock()
	// Counters already queued still reach the database, unless it is so slow
	// that shutting down would hang: then the rest is dropped.
	done := make(chan struct{})
	go func() { h.statWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(statFlushTimeout):
		h.statStop()
		h.statsMu.Lock()
		n := len(h.statQ)
		h.statQ = nil
		h.statsMu.Unlock()
		h.log.Warn("statistics dropped: the database didn't finish in time", "sessions", n)
		<-done // the writer stops at its next write
	}
	h.statStop()
}

func random() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// sameSecret compares two secrets in constant time (hashed first, so their
// lengths don't show either).
func sameSecret(a, b string) bool {
	return subtle.ConstantTimeCompare(tokenHash(a), tokenHash(b)) == 1
}

func send(ctx context.Context, c frameConn, m proto.Message, id string) error {
	b, err := proto.Encode(m, id)
	if err != nil {
		return err
	}
	return c.Write(ctx, b)
}

func errMsg(code, msg string) *proto.Error { return &proto.Error{Code: code, Message: msg} }

// wsURL is the WebSocket base URL clients reached this server at.
func wsURL(r *http.Request) string {
	scheme := "ws"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "wss"
	}
	return scheme + "://" + r.Host
}

func (h *Hub) viaOf(r *http.Request) via {
	return via{wsBase: wsURL(r), stun: h.stunAddr(r), ip: h.clientIP(r)}
}

// allowConnect applies the per-IP request rate to a new connection.
func (h *Hub) allowConnect(w http.ResponseWriter, r *http.Request) bool {
	h.mu.Lock()
	ok := h.allowIPLocked(h.clientIP(r))
	h.mu.Unlock()
	if !ok {
		w.Header().Set("Retry-After", "60")
		http.Error(w, h.rateLimited().Message, http.StatusTooManyRequests)
	}
	return ok
}

// stunAddr is the STUN address to announce: the host clients used, on the
// STUN port.
func (h *Hub) stunAddr(r *http.Request) string {
	if h.cfg.STUNListen == "" {
		return ""
	}
	_, port, err := net.SplitHostPort(h.cfg.STUNListen)
	if err != nil {
		return ""
	}
	host := r.Host
	if hh, _, err := net.SplitHostPort(r.Host); err == nil {
		host = hh
	}
	return net.JoinHostPort(host, port)
}

func (h *Hub) serveWS(w http.ResponseWriter, r *http.Request) {
	if !h.allowConnect(w, r) {
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // browsers on other origins; auth is by key
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxMessage)
	h.control(r.Context(), h.viaOf(r), wsConn{ws, websocket.MessageText})
}

// control runs one device's control connection until it ends.
func (h *Hub) control(ctx context.Context, v via, c frameConn) {
	d, err := h.authenticate(ctx, v, c)
	if err != nil || d == nil {
		return
	}
	defer h.disconnect(d)
	for {
		b, err := c.Read(ctx)
		if err != nil {
			return
		}
		env, m, err := proto.Decode(b)
		if err != nil {
			send(ctx, c, errMsg(proto.CodeBadRequest, err.Error()), env.ID)
			continue
		}
		if !h.allowRequest(d) {
			send(ctx, c, h.rateLimited(), env.ID)
			continue
		}
		if reply := h.handle(ctx, d, m); reply != nil {
			send(ctx, c, reply, env.ID)
		}
	}
}

// authenticate runs challenge → auth → welcome; nil means refused (the
// reason was sent).
func (h *Hub) authenticate(ctx context.Context, v via, c frameConn) (*device, error) {
	actx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	nonce := make([]byte, 32)
	rand.Read(nonce)
	if err := send(actx, c, proto.Challenge{Nonce: nonce, TokenRequired: h.cfg.Token != ""}, ""); err != nil {
		return nil, err
	}
	b, err := c.Read(actx)
	if err != nil {
		return nil, err
	}
	_, m, err := proto.Decode(b)
	a, ok := m.(*proto.Auth)
	refuse := func(code, msg string) (*device, error) {
		send(actx, c, errMsg(code, msg), "")
		c.Close(msg)
		return nil, nil
	}
	switch {
	case err != nil && err == proto.ErrVersion:
		return refuse(proto.CodeVersion, "unsupported protocol version")
	case err != nil || !ok:
		return refuse(proto.CodeBadRequest, "expected auth")
	case len(a.Key) != ed25519.PublicKeySize || !ed25519.Verify(a.Key, append([]byte(proto.AuthLabel), nonce...), a.Sig):
		return refuse(proto.CodeUnauthorized, "bad signature")
	case h.cfg.Token != "" && !sameSecret(a.Token, h.cfg.Token):
		return refuse(proto.CodeUnauthorized, "instance token required")
	}
	id := identity.IDOf(a.Key)
	logID := id
	if a.Anonymous {
		logID = "anonymous"
	}
	if banned, err := h.store.Banned(ctx, id); err != nil {
		return refuse(proto.CodeBadRequest, "server error")
	} else if banned {
		h.log.Info("refused banned device", "device", logID)
		return refuse(proto.CodeForbidden, "this device is banned on this server")
	}
	if no, why := h.pluginRefuses(actx, id, v.ip); no {
		h.log.Info("sign-in refused by a plugin", "device", logID, "reason", why)
		return refuse(proto.CodeForbidden, "this server's sign-in rules refused this device")
	}
	d := &device{id: id, key: a.Key, conn: c, via: v, limit: perMinute(h.Quota().RequestsPerMinute), anon: a.Anonymous}
	h.mu.Lock()
	old := h.devices[id] // the same device reconnected
	h.devices[id] = d
	h.mu.Unlock()
	if old != nil {
		old.conn.Close("replaced by a new connection") // outside h.mu, as in Kick
	}
	h.log.Info("device connected", "device", logID)
	return d, send(ctx, c, proto.Welcome{DeviceID: id, STUN: v.stun}, "")
}

func (h *Hub) disconnect(d *device) {
	h.mu.Lock()
	if h.devices[d.id] == d {
		delete(h.devices, d.id)
	}
	for k, t := range h.tickets {
		if t.code && t.device == d.id {
			delete(h.tickets, k)
		}
	}
	h.mu.Unlock()
	h.log.Info("device disconnected", "device", d.logID())
}

func (h *Hub) peerLocked(id string) proto.Message {
	d := h.devices[id]
	if d == nil {
		return errMsg(proto.CodeNotFound, "device not connected")
	}
	return &proto.Peer{DeviceID: d.id, Key: d.key, Online: true, Endpoints: d.endpoints, Transports: d.accepts}
}

func (h *Hub) handle(ctx context.Context, d *device, m proto.Message) proto.Message {
	switch m := m.(type) {
	case *proto.Register:
		h.mu.Lock()
		defer h.mu.Unlock()
		d.endpoints, d.accepts = m.Endpoints, m.Transports
		return h.peerLocked(d.id)
	case *proto.Lookup:
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.peerLocked(m.DeviceID)
	case *proto.TicketIssue:
		ttl := ticketTTL
		if m.TTLSeconds > 0 {
			ttl = min(max(time.Duration(m.TTLSeconds)*time.Second, ticketTTLMin), ticketTTLMax)
		}
		t := proto.Ticket{Ticket: random(), Expires: h.now().Add(ttl).UTC().Truncate(time.Second)}
		h.mu.Lock()
		defer h.mu.Unlock()
		if m.Code {
			if t.Ticket = h.freeSlotLocked(); t.Ticket == "" {
				return errMsg(proto.CodeRateLimited, "too many codes are open on this server; try again shortly")
			}
		}
		h.tickets[t.Ticket] = ticket{device: d.id, expires: t.Expires, code: m.Code}
		return &t
	case *proto.TicketRedeem:
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.tooManyMissesLocked(d.via.ip) {
			return errMsg(proto.CodeRateLimited, "too many unknown tickets or codes; try again in a minute")
		}
		t, ok := h.tickets[m.Ticket]
		if !ok || h.now().After(t.expires) {
			h.missLocked(d.via.ip)
			return errMsg(proto.CodeNotFound, "unknown or expired ticket")
		}
		return h.peerLocked(t.device)
	case *proto.Signal:
		h.mu.Lock()
		to := h.devices[m.To]
		h.mu.Unlock()
		if to == nil {
			return errMsg(proto.CodeNotFound, "device not connected")
		}
		m.From = d.id
		// Only metadata is logged: never m.Data.
		h.log.Debug("signal", "kind", m.Kind, "from", d.logID(), "to", m.To)
		send(ctx, to.conn, m, "")
		return nil
	case *proto.RelayOpen:
		return h.openRelay(ctx, d, m)
	case *proto.DropCreate:
		return h.createDrop(ctx, d, m)
	case *proto.DropList:
		return h.listDrops(ctx, d)
	case *proto.DropDelete:
		return h.deleteDrop(ctx, d, m.ID)
	}
	return errMsg(proto.CodeBadRequest, "unexpected "+proto.Type(m))
}

// freeSlotLocked picks an unused code slot number: random 1-999 first (short
// codes), then 1000-9999. Expired slots count as free. Slots are
// unpredictable, so open codes can't be guessed from ones seen before.
func (h *Hub) freeSlotLocked() string {
	for _, top := range []int64{1000, 10000} {
		for range 50 {
			n, err := rand.Int(rand.Reader, big.NewInt(top-1))
			if err != nil {
				return ""
			}
			s := strconv.FormatInt(1+n.Int64(), 10)
			if t, ok := h.tickets[s]; !ok || h.now().After(t.expires) {
				return s
			}
		}
	}
	return ""
}
