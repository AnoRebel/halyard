package server

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/AnoRebel/halyard/server/internal/advisory"
	"github.com/AnoRebel/halyard/server/internal/hub"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// AdvisoryStatus is the release advisory as admins see it. Enabled is
// false unless advisory_check is on and this build knows its release host.
type AdvisoryStatus struct {
	Enabled bool `json:"enabled"`
	advisory.Advisory
}

// Settings are what admins can change at run time (until restart; the
// config file is what persists).
type Settings struct {
	Limits             Limits `json:"limits"`
	UsageRetentionDays int    `json:"usage_retention_days"`
}

// admin serves /v1/admin/*: bans and run-time settings, behind the admin
// token. Without an admin_token the admin API does not exist.
func (s *Server) admin(st *store.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/admin/bans", func(w http.ResponseWriter, r *http.Request) {
		bans, err := st.Bans(r.Context())
		if err != nil {
			http.Error(w, "store error", http.StatusInternalServerError)
			return
		}
		if bans == nil {
			bans = []store.Ban{}
		}
		writeJSON(w, http.StatusOK, bans)
	})
	mux.HandleFunc("PUT /v1/admin/bans/{device}", func(w http.ResponseWriter, r *http.Request) {
		id := deviceID(r)
		var body struct {
			Reason string `json:"reason"`
		}
		if r.ContentLength != 0 {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
				http.Error(w, "body: "+err.Error(), http.StatusBadRequest)
				return
			}
		}
		if id == "" || len(id) > 128 || len(body.Reason) > 500 {
			http.Error(w, "device ID up to 128 characters, reason up to 500", http.StatusBadRequest)
			return
		}
		if err := st.AddBan(r.Context(), id, body.Reason); err != nil {
			http.Error(w, "store error", http.StatusInternalServerError)
			return
		}
		s.Hub.Kick(id, "this device is banned on this server")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /v1/admin/bans/{device}", func(w http.ResponseWriter, r *http.Request) {
		ok, err := st.RemoveBan(r.Context(), deviceID(r))
		switch {
		case err != nil:
			http.Error(w, "store error", http.StatusInternalServerError)
		case !ok:
			http.Error(w, "not banned", http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("GET /v1/admin/advisory", func(w http.ResponseWriter, r *http.Request) {
		if s.Advisory == nil {
			writeJSON(w, http.StatusOK, AdvisoryStatus{Advisory: advisory.Advisory{Current: version.Version}})
			return
		}
		writeJSON(w, http.StatusOK, AdvisoryStatus{Enabled: true, Advisory: s.Advisory.Last()})
	})
	mux.HandleFunc("GET /v1/admin/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, Settings{Limits: limitsOf(s.Hub.Quota()), UsageRetentionDays: s.Hub.Retention()})
	})
	mux.HandleFunc("PUT /v1/admin/settings", func(w http.ResponseWriter, r *http.Request) {
		var in Settings
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			http.Error(w, "body: "+err.Error(), http.StatusBadRequest)
			return
		}
		l := in.Limits
		if l.SessionBytes < 0 || l.DayBytes < 0 || l.BandwidthBytes < 0 || l.ConcurrentRelays < 0 ||
			l.RelayTTLSeconds < 0 || l.RequestsPerMinute < 0 || l.DropTTLSeconds < 0 || l.DropStorageBytes < 0 || in.UsageRetentionDays < 0 {
			http.Error(w, "values must be 0 (unlimited) or more", http.StatusBadRequest)
			return
		}
		s.Hub.SetQuota(l.quota())
		s.Hub.SetRetention(in.UsageRetentionDays)
		s.Hub.Prune(r.Context())
		writeJSON(w, http.StatusOK, in)
	})
	mux.HandleFunc("GET /v1/admin/stats", func(w http.ResponseWriter, r *http.Request) {
		rows, err := st.Stats(r.Context())
		if err != nil {
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, StatsView{Settings: s.Hub.StatsSettings(), Counters: rows})
	})
	mux.HandleFunc("PUT /v1/admin/stats", func(w http.ResponseWriter, r *http.Request) {
		var in hub.StatsSettings
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			http.Error(w, "body: "+err.Error(), http.StatusBadRequest)
			return
		}
		s.Hub.SetStatsSettings(in)
		writeJSON(w, http.StatusOK, in)
	})
	mux.HandleFunc("DELETE /v1/admin/stats", func(w http.ResponseWriter, r *http.Request) {
		if err := st.ClearStats(r.Context()); err != nil {
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return s.requireAdmin(mux)
}

// requireAdmin lets requests through to h only with the admin token; with
// no admin_token set, h does not exist.
func (s *Server) requireAdmin(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.AdminToken == "" {
			http.Error(w, "the admin API is off; set admin_token to use it", http.StatusNotFound)
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.AdminToken)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="halyard-admin"`)
			http.Error(w, "admin token required", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

// StatsView is GET /v1/admin/stats: the switches in force and every
// counter, newest day first.
type StatsView struct {
	Settings hub.StatsSettings `json:"settings"`
	Counters []store.StatRow   `json:"counters"`
}

// deviceID is the {device} path value, also accepted as displayed
// (grouped with dashes, any case).
func deviceID(r *http.Request) string {
	return strings.ToLower(strings.ReplaceAll(r.PathValue("device"), "-", ""))
}
