// Package server is halyard-server's HTTP surface.
package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/version"
	"github.com/AnoRebel/halyard/server/internal/config"
)

// Server serves the HTTP API.
type Server struct {
	cfg config.Config
	mux *http.ServeMux
}

// New builds the server for cfg.
func New(cfg config.Config) *Server {
	s := &Server{cfg: cfg, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /version", s.version)
	s.mux.HandleFunc("GET /v1/config", s.publicConfig)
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

func (s *Server) publicConfig(w http.ResponseWriter, _ *http.Request) {
	q := s.cfg.Quota
	writeJSON(w, http.StatusOK, PublicConfig{
		Profile:       s.cfg.Profile,
		Version:       version.Version,
		TokenRequired: s.cfg.Token != "",
		STUN:          s.cfg.STUNListen != "",
		Limits: Limits{
			SessionBytes:      int64(q.SessionBytes),
			DayBytes:          int64(q.DayBytes),
			BandwidthBytes:    int64(q.Bandwidth),
			ConcurrentRelays:  q.ConcurrentRelays,
			RelayTTLSeconds:   int64(time.Duration(q.RelayTTL) / time.Second),
			RequestsPerMinute: q.RequestsPerMinute,
		},
	})
}
