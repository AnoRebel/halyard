// Package server is halyard-server's HTTP surface.
package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/AnoRebel/halyard/server/internal/advisory"
	"github.com/AnoRebel/halyard/server/internal/config"
	"github.com/AnoRebel/halyard/server/internal/hub"
	"github.com/AnoRebel/halyard/server/internal/store"
	"github.com/AnoRebel/halyard/server/internal/web"
)

// Server serves the HTTP API.
type Server struct {
	cfg config.Config
	mux *http.ServeMux
	Hub *hub.Hub
	// Advisory, when set, reports newer releases at /v1/admin/advisory.
	Advisory *advisory.Checker
}

// New builds the server for cfg; st holds its state.
func New(cfg config.Config, st *store.Store, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, mux: http.NewServeMux(), Hub: hub.New(cfg, st, log)}
	s.Hub.Register(s.mux)
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /version", s.version)
	s.mux.HandleFunc("GET /v1/config", s.publicConfig)
	s.mux.Handle("/v1/admin/", s.admin(st))
	if cfg.Stats.MetricsOnMain {
		s.mux.Handle("GET /metrics", s.requireAdmin(s.Hub.MetricsHandler("")))
	}
	s.mux.Handle("/docs/", web.DocsHandler(cfg.DocsDir))
	s.mux.Handle("GET /docs", http.RedirectHandler("/docs/", http.StatusMovedPermanently))
	s.mux.Handle("/", web.Handler(cfg.WebDir))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"version": version.Version})
}

// Limits are the quotas clients see; 0 means unlimited.
type Limits struct {
	SessionBytes      int64 `json:"session_bytes"`
	DayBytes          int64 `json:"day_bytes"`
	BandwidthBytes    int64 `json:"bandwidth_bytes_per_second"`
	ConcurrentRelays  int   `json:"concurrent_relays"`
	RelayTTLSeconds   int64 `json:"relay_ttl_seconds"`
	RequestsPerMinute int   `json:"requests_per_minute"`
	DropTTLSeconds    int64 `json:"drop_ttl_seconds"`
	DropStorageBytes  int64 `json:"drop_storage_bytes"`
}

// PublicConfig is what any client may read: enough to show limits and to
// connect, nothing secret.
type PublicConfig struct {
	Profile       string `json:"profile"`
	Version       string `json:"version"`
	TokenRequired bool   `json:"token_required"`
	STUN          bool   `json:"stun"`
	Limits        Limits `json:"limits"`
}

func limitsOf(q config.Quota) Limits {
	return Limits{
		SessionBytes:      int64(q.SessionBytes),
		DayBytes:          int64(q.DayBytes),
		BandwidthBytes:    int64(q.Bandwidth),
		ConcurrentRelays:  q.ConcurrentRelays,
		RelayTTLSeconds:   int64(time.Duration(q.RelayTTL) / time.Second),
		RequestsPerMinute: q.RequestsPerMinute,
		DropTTLSeconds:    int64(time.Duration(q.DropTTL) / time.Second),
		DropStorageBytes:  int64(q.DropStorage),
	}
}

func (l Limits) quota() config.Quota {
	return config.Quota{
		SessionBytes:      config.Size(l.SessionBytes),
		DayBytes:          config.Size(l.DayBytes),
		Bandwidth:         config.Size(l.BandwidthBytes),
		ConcurrentRelays:  l.ConcurrentRelays,
		RelayTTL:          config.Duration(time.Duration(l.RelayTTLSeconds) * time.Second),
		RequestsPerMinute: l.RequestsPerMinute,
		DropTTL:           config.Duration(time.Duration(l.DropTTLSeconds) * time.Second),
		DropStorage:       config.Size(l.DropStorageBytes),
	}
}

func (s *Server) publicConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, PublicConfig{
		Profile:       s.cfg.Profile,
		Version:       version.Version,
		TokenRequired: s.cfg.Token != "",
		STUN:          s.cfg.STUNListen != "",
		Limits:        limitsOf(s.Hub.Quota()),
	})
}
