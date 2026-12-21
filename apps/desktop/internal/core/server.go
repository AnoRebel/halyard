package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/peers"
)

// serverFile holds the rendezvous server the app connects to at start.
const serverFile = "server.json"

type serverSetting struct {
	URL   string `json:"url"`
	Token string `json:"token,omitempty"`
}

// ServerView is the saved server and what the engine uses now.
type ServerView struct {
	URL    string `json:"url"`
	Token  string `json:"token"`
	Active string `json:"active"`          // the server the engine uses now ("" for none)
	Error  string `json:"error,omitempty"` // why connecting failed
	// Restart: the engine keeps the server it has until Halyard restarts.
	Restart bool `json:"restart,omitempty"`
}

func loadServer(state string) serverSetting {
	var s serverSetting
	if b, err := os.ReadFile(filepath.Join(state, serverFile)); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

func saveServer(state string, s serverSetting) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := filepath.Join(state, serverFile+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil { // the token stays private
		return err
	}
	return os.Rename(tmp, filepath.Join(state, serverFile))
}

// checkServerURL accepts what `halyard --server` does: wss://HOST/v1/ws, or
// https://HOST (HTTP-only mode); ws:// and http:// only for this machine.
func checkServerURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("enter the server's address, like wss://halyard.example.com/v1/ws")
	}
	switch u.Scheme {
	case "wss", "https":
		return nil
	case "ws", "http":
		if h := u.Hostname(); h == "localhost" || h == "127.0.0.1" || h == "::1" {
			return nil
		}
		return fmt.Errorf("%s must use %ss", u.Host, u.Scheme)
	}
	return errors.New("the address starts with wss:// or https://")
}

// linkServerURL turns a link's https://HOST into the WebSocket address
// (which falls back to HTTP-only mode when WebSockets are blocked).
func linkServerURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	scheme := "wss"
	if u.Scheme == "http" {
		scheme = "ws"
	}
	return scheme + "://" + u.Host + "/v1/ws"
}

func sameServer(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	return err1 == nil && err2 == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

// connectSaved connects the engine to the saved server, if any.
func (s *Service) connectSaved() {
	set := loadServer(s.core.StateDir)
	if set.URL == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := s.core.Client.UseServer(ctx, set.URL, set.Token)
	s.setServerErr(err)
}

func (s *Service) setServerErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.serverErr = ""
	if err != nil {
		s.serverErr = err.Error()
	}
}

// Server returns the saved server and the one in use.
func (s *Service) Server(ctx context.Context) (ServerView, error) {
	if err := s.ready(); err != nil {
		return ServerView{}, err
	}
	set := loadServer(s.core.StateDir)
	cur, err := s.core.Client.Server(ctx)
	if err != nil {
		return ServerView{}, err
	}
	s.mu.Lock()
	v := ServerView{URL: set.URL, Token: set.Token, Active: cur.URL, Error: s.serverErr}
	s.mu.Unlock()
	if cur.URL != "" && cur.URL != set.URL {
		v.Restart, v.Error = true, ""
	}
	return v, nil
}

// SetServer saves the server to use (empty for none) and connects to it
// now when the engine has none yet.
func (s *Service) SetServer(ctx context.Context, server, token string) (ServerView, error) {
	if err := s.ready(); err != nil {
		return ServerView{}, err
	}
	server, token = strings.TrimSpace(server), strings.TrimSpace(token)
	if server != "" {
		if err := checkServerURL(server); err != nil {
			return ServerView{}, err
		}
	}
	if err := saveServer(s.core.StateDir, serverSetting{URL: server, Token: token}); err != nil {
		return ServerView{}, err
	}
	s.setServerErr(nil)
	if cur, err := s.core.Client.Server(ctx); err == nil && cur.URL == "" && server != "" {
		_, err := s.core.Client.UseServer(ctx, server, token)
		s.setServerErr(err)
	}
	return s.Server(ctx)
}

// UseLinkServer connects to a link's server for this run, without saving
// it, when the engine has no server; a link for another server than the
// one in use is refused.
func (s *Service) UseLinkServer(ctx context.Context, server string) error {
	if err := s.ready(); err != nil {
		return err
	}
	cur, err := s.core.Client.Server(ctx)
	if err != nil {
		return err
	}
	if cur.URL != "" {
		if sameServer(cur.URL, server) {
			return nil
		}
		return fmt.Errorf("this link is for %s, but Halyard uses %s", hostOf(server), hostOf(cur.URL))
	}
	_, err = s.core.Client.UseServer(ctx, linkServerURL(server), "")
	return err
}

// UseLinkServerFromNow saves a link's server as the one to use.
func (s *Service) UseLinkServerFromNow(ctx context.Context, server string) (ServerView, error) {
	return s.SetServer(ctx, linkServerURL(server), "")
}

// JoinCode uses a one-shot code another device shows; what it sends then
// waits in Receive for an answer. anonymous uses a throwaway identity for
// it instead of this device's.
func (s *Service) JoinCode(ctx context.Context, code string, anonymous bool) (peers.Peer, error) {
	if err := s.ready(); err != nil {
		return peers.Peer{}, err
	}
	return s.core.Client.JoinCode(ctx, strings.TrimSpace(code), anonymous)
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}
