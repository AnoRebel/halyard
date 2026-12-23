package hub

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/server/internal/store"
)

// Server statistics: aggregate counters of the sessions the server carried
// (relays and drops) by path, mode and result. They never hold devices,
// addresses or file names. Anonymous sessions add to the totals only,
// unless the admin includes them. Counters are kept in the database only
// when stats are enabled; Prometheus metrics (WriteMetrics) are counted in
// memory either way and served only when configured.

// StatsSettings are the admin's switches (config [stats], changed at run
// time with PUT /v1/admin/stats until restart).
type StatsSettings struct {
	Enabled          bool `json:"enabled"`
	IncludeAnonymous bool `json:"include_anonymous"`
}

type statKey struct{ path, mode, result string }

type statVal struct{ sessions, bytes int64 }

// durBuckets are the session duration histogram's bounds, in seconds.
var durBuckets = []float64{1, 10, 60, 600, 3600}

type histogram struct {
	counts []int64 // per bucket, then +Inf
	sum    float64
	n      int64
}

type metrics struct {
	mu  sync.Mutex
	all statVal
	by  map[statKey]*statVal
	dur map[string]*histogram // by path
}

// StatsSettings returns the switches in force.
func (h *Hub) StatsSettings() StatsSettings {
	h.statsMu.Lock()
	defer h.statsMu.Unlock()
	return h.statsSet
}

// SetStatsSettings changes them (until restart).
func (h *Hub) SetStatsSettings(s StatsSettings) {
	h.statsMu.Lock()
	h.statsSet = s
	h.statsMu.Unlock()
}

// countSession records one session that ended.
func (h *Hub) countSession(path, mode, result string, n int64, dur time.Duration, anon bool) {
	set := h.StatsSettings()
	detailed := !anon || set.IncludeAnonymous
	m := &h.metrics
	m.mu.Lock()
	m.all.sessions++
	m.all.bytes += n
	if detailed {
		if m.by == nil {
			m.by, m.dur = map[statKey]*statVal{}, map[string]*histogram{}
		}
		k := statKey{path, mode, result}
		v := m.by[k]
		if v == nil {
			v = &statVal{}
			m.by[k] = v
		}
		v.sessions++
		v.bytes += n
		hg := m.dur[path]
		if hg == nil {
			hg = &histogram{counts: make([]int64, len(durBuckets)+1)}
			m.dur[path] = hg
		}
		s := dur.Seconds()
		i := sort.SearchFloat64s(durBuckets, s)
		hg.counts[i]++
		hg.sum += s
		hg.n++
	}
	m.mu.Unlock()
	if !set.Enabled && !h.metricsOn() {
		return
	}
	day := store.Day(h.now())
	var ws []statWrite
	if detailed { // before the total, so a reader that sees the total sees this too
		ws = append(ws, statWrite{day, path, mode, result, n})
	}
	h.queueStats(append(ws, statWrite{day, "all", "", "", n})...)
}

type statWrite struct {
	day, path, mode, result string
	n                       int64
}

// maxStatQueue bounds the sessions whose counters wait for a slow database.
const maxStatQueue = 10000

// statTimeout bounds one counter write, so a stuck database can't hold up
// shutting down.
const statTimeout = 5 * time.Second

// statFlushTimeout bounds how long Close waits for queued counters in all.
var statFlushTimeout = 30 * time.Second

// queueStats has one session's counters written to the database in order,
// by one goroutine at a time (never under the hub's lock: the caller may
// hold it). A session's counters are kept or dropped together.
func (h *Hub) queueStats(ws ...statWrite) {
	h.statsMu.Lock()
	if h.statDone {
		warn := !h.statWarn
		h.statWarn = true
		h.statsMu.Unlock()
		if warn { // once: every session ending during shutdown would repeat it
			h.log.Warn("statistics dropped: the server is shutting down")
		}
		return
	}
	h.statQ = append(h.statQ, ws)
	if over := len(h.statQ) - maxStatQueue; over > 0 { // the database can't keep up: keep the newest
		h.statQ = h.statQ[over:]
		h.log.Warn("statistics dropped: the database is too slow", "sessions", over)
	}
	start := !h.statBusy
	if start {
		h.statBusy = true
		h.statWG.Add(1)
	}
	h.statsMu.Unlock()
	if start {
		go h.writeStats()
	}
}

func (h *Hub) writeStats() {
	defer h.statWG.Done()
	for {
		h.statsMu.Lock()
		q := h.statQ
		h.statQ = nil
		if len(q) == 0 {
			h.statBusy = false
			h.statsMu.Unlock()
			return
		}
		h.statsMu.Unlock()
		for _, ws := range q {
			if h.statCtx.Err() != nil { // Close gave up waiting
				h.statsMu.Lock()
				h.statBusy = false
				h.statQ = nil
				h.statsMu.Unlock()
				return
			}
			for _, w := range ws {
				ctx, cancel := context.WithTimeout(h.statCtx, statTimeout)
				if err := h.addStat(ctx, w.day, w.path, w.mode, w.result, w.n); err != nil {
					h.log.Error("recording statistics", "err", err)
				}
				cancel()
			}
		}
	}
}

// metricsOn: /metrics is served, so the counters are kept in the database
// too and survive a restart.
func (h *Hub) metricsOn() bool {
	return h.cfg.Stats.MetricsListen != "" || h.cfg.Stats.MetricsOnMain
}

// loadMetrics starts the metrics' counters from the totals kept in the
// database, so they carry on across restarts. The duration histogram
// starts empty: durations aren't kept.
func (h *Hub) loadMetrics(ctx context.Context) error {
	rows, err := h.store.StatTotals(ctx)
	if err != nil {
		return err
	}
	m := &h.metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		if r.Path == "all" {
			m.all = statVal{r.Sessions, r.Bytes}
			continue
		}
		if m.by == nil {
			m.by, m.dur = map[statKey]*statVal{}, map[string]*histogram{}
		}
		m.by[statKey{r.Path, r.Mode, r.Result}] = &statVal{r.Sessions, r.Bytes}
	}
	return nil
}

// relayResult names how a relay ended, for statistics.
func relayResult(joined bool, reason string) string {
	switch {
	case !joined:
		return "unjoined"
	case reason == "":
		return "ended"
	case strings.HasPrefix(reason, "quota_exceeded"):
		return "limit"
	}
	return "kicked"
}

// WriteMetrics writes the Prometheus text exposition of the counters.
func (h *Hub) WriteMetrics(w io.Writer) {
	h.mu.Lock()
	devices, relays := len(h.devices), len(h.relays)/2
	h.mu.Unlock()
	m := &h.metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	fmt.Fprintln(w, "# HELP halyard_sessions_all_total Relayed and dropped sessions that ended, anonymous ones included.")
	fmt.Fprintln(w, "# TYPE halyard_sessions_all_total counter")
	fmt.Fprintf(w, "halyard_sessions_all_total %d\n", m.all.sessions)
	fmt.Fprintln(w, "# HELP halyard_session_bytes_all_total Bytes those sessions carried.")
	fmt.Fprintln(w, "# TYPE halyard_session_bytes_all_total counter")
	fmt.Fprintf(w, "halyard_session_bytes_all_total %d\n", m.all.bytes)
	keys := make([]statKey, 0, len(m.by))
	for k := range m.by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		return a.path+"\x00"+a.mode+"\x00"+a.result < b.path+"\x00"+b.mode+"\x00"+b.result
	})
	label := func(k statKey) string {
		return fmt.Sprintf(`{path=%q,mode=%q,result=%q}`, k.path, k.mode, k.result)
	}
	fmt.Fprintln(w, "# HELP halyard_sessions_total Sessions that ended, by path, mode and result (anonymous ones only if included).")
	fmt.Fprintln(w, "# TYPE halyard_sessions_total counter")
	for _, k := range keys {
		fmt.Fprintf(w, "halyard_sessions_total%s %d\n", label(k), m.by[k].sessions)
	}
	fmt.Fprintln(w, "# HELP halyard_session_bytes_total Bytes those sessions carried.")
	fmt.Fprintln(w, "# TYPE halyard_session_bytes_total counter")
	for _, k := range keys {
		fmt.Fprintf(w, "halyard_session_bytes_total%s %d\n", label(k), m.by[k].bytes)
	}
	paths := make([]string, 0, len(m.dur))
	for p := range m.dur {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	fmt.Fprintln(w, "# HELP halyard_session_duration_seconds How long sessions lasted, by path.")
	fmt.Fprintln(w, "# TYPE halyard_session_duration_seconds histogram")
	for _, p := range paths {
		hg := m.dur[p]
		var cum int64
		for i, b := range durBuckets {
			cum += hg.counts[i]
			fmt.Fprintf(w, "halyard_session_duration_seconds_bucket{path=%q,le=\"%g\"} %d\n", p, b, cum)
		}
		fmt.Fprintf(w, "halyard_session_duration_seconds_bucket{path=%q,le=\"+Inf\"} %d\n", p, hg.n)
		fmt.Fprintf(w, "halyard_session_duration_seconds_sum{path=%q} %g\n", p, hg.sum)
		fmt.Fprintf(w, "halyard_session_duration_seconds_count{path=%q} %d\n", p, hg.n)
	}
	fmt.Fprintln(w, "# HELP halyard_devices_connected Devices signed in now.")
	fmt.Fprintln(w, "# TYPE halyard_devices_connected gauge")
	fmt.Fprintf(w, "halyard_devices_connected %d\n", devices)
	fmt.Fprintln(w, "# HELP halyard_relays_open Relays open now.")
	fmt.Fprintln(w, "# TYPE halyard_relays_open gauge")
	fmt.Fprintf(w, "halyard_relays_open %d\n", relays)
}

// MetricsHandler serves WriteMetrics; token, when set, is the bearer token
// it needs.
func (h *Hub) MetricsHandler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" && !sameSecret(r.Header.Get("Authorization"), "Bearer "+token) {
			http.Error(w, "metrics token required", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		h.WriteMetrics(w)
	})
}
