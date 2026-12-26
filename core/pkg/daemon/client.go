package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/foldersync"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/themes"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

// ErrNotRunning means no daemon is running for the state directory.
var ErrNotRunning = errors.New("no halyard daemon is running")

// StatusError is an error response from the daemon.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string { return e.Message }

// Client talks to a running daemon.
type Client struct {
	http  *http.Client
	token string
}

// Connect finds the daemon for stateDir and checks that it answers.
func Connect(ctx context.Context, stateDir string) (*Client, error) {
	ib, err := os.ReadFile(filepath.Join(stateDir, InfoFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotRunning
	}
	if err != nil {
		return nil, err
	}
	var info Info
	if err := json.Unmarshal(ib, &info); err != nil {
		return nil, err
	}
	tb, err := os.ReadFile(filepath.Join(stateDir, TokenFile))
	if err != nil {
		return nil, ErrNotRunning
	}
	c := &Client{token: strings.TrimSpace(string(tb)), http: &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, info.Network, info.Address)
		}},
	}}
	if err := c.do(ctx, "GET", "/v1/version", nil, nil); err != nil {
		if errors.As(err, new(*StatusError)) {
			return nil, err // a daemon answered, but refused us
		}
		return nil, ErrNotRunning // stale info file from a daemon that died
	}
	return c, nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://halyard"+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e apiError
		json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return &StatusError{Code: resp.StatusCode, Message: e.Error}
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// Sessions lists sessions known to the daemon.
func (c *Client) Sessions(ctx context.Context) ([]engine.SessionInfo, error) {
	var r struct {
		Sessions []engine.SessionInfo `json:"sessions"`
	}
	return r.Sessions, c.do(ctx, "GET", "/v1/sessions", nil, &r)
}

// PeersQuery selects what Peers looks at and measures.
type PeersQuery struct {
	Sources   []string // default all
	NoLatency bool     // don't measure latency while listing
	Speed     bool     // also run a speed test on each connection
}

// Peers lists paired and discovered peers, with each paired peer's
// connections, measured as q asks.
func (c *Client) Peers(ctx context.Context, q PeersQuery) ([]engine.PeerConnections, error) {
	var r struct {
		Peers []engine.PeerConnections `json:"peers"`
	}
	v := url.Values{}
	if len(q.Sources) > 0 {
		v.Set("source", strings.Join(q.Sources, ","))
	}
	if q.NoLatency {
		v.Set("latency", "0")
	}
	if q.Speed {
		v.Set("speed", "1")
	}
	path := "/v1/peers"
	if len(v) > 0 {
		path += "?" + v.Encode()
	}
	return r.Peers, c.do(ctx, "GET", path, nil, &r)
}

// TestPeer measures the paired peer ref over one connection, or all of
// them when connection is "": latency, and speed when speed is set.
func (c *Client) TestPeer(ctx context.Context, ref, connection string, speed bool) ([]engine.ConnectionResult, error) {
	var r struct {
		Results []engine.ConnectionResult `json:"results"`
	}
	body := map[string]any{"connection": connection, "speed": speed}
	return r.Results, c.do(ctx, "POST", "/v1/peers/"+url.PathEscape(ref)+"/test", body, &r)
}

// PeerHistory returns the kept test results for a paired device, oldest first.
func (c *Client) PeerHistory(ctx context.Context, ref string) ([]engine.HistoryEntry, error) {
	var r struct {
		History []engine.HistoryEntry `json:"history"`
	}
	return r.History, c.do(ctx, "GET", "/v1/peers/"+url.PathEscape(ref)+"/history", nil, &r)
}

// RemovePeer unpairs a device (name or ID prefix).
func (c *Client) RemovePeer(ctx context.Context, ref string) error {
	return c.do(ctx, "DELETE", "/v1/peers/"+url.PathEscape(ref), nil, nil)
}

// ReceiveSettings returns where transfers are saved and when to ask.
func (c *Client) ReceiveSettings(ctx context.Context) (engine.ReceiveSettings, error) {
	var s engine.ReceiveSettings
	return s, c.do(ctx, "GET", "/v1/receive", nil, &s)
}

// SetReceiveSettings saves them (an empty Dest is the default folder).
func (c *Client) SetReceiveSettings(ctx context.Context, s engine.ReceiveSettings) (engine.ReceiveSettings, error) {
	var out engine.ReceiveSettings
	return out, c.do(ctx, "PUT", "/v1/receive", s, &out)
}

// Requests lists received transfers waiting for an answer.
func (c *Client) Requests(ctx context.Context) ([]engine.Request, error) {
	var r struct {
		Requests []engine.Request `json:"requests"`
	}
	return r.Requests, c.do(ctx, "GET", "/v1/requests", nil, &r)
}

// Answer accepts or declines a waiting transfer.
func (c *Client) Answer(ctx context.Context, session string, accept bool) error {
	verb := "decline"
	if accept {
		verb = "accept"
	}
	return c.do(ctx, "POST", "/v1/requests/"+url.PathEscape(session)+"/"+verb, nil, nil)
}

// AnswerChoice accepts only some files of a waiting transfer
// (engine.AnswerChoice). A wrong ZIP password is a StatusError with code 422.
func (c *Client) AnswerChoice(ctx context.Context, session string, ch transfer.Choice) error {
	return c.do(ctx, "POST", "/v1/requests/"+url.PathEscape(session)+"/accept", ch, nil)
}

// Files lists the files of a waiting, unfinished or partial received
// transfer.
func (c *Client) Files(ctx context.Context, session string) ([]engine.SessionFile, error) {
	var r struct {
		Files []engine.SessionFile `json:"files"`
	}
	return r.Files, c.do(ctx, "GET", "/v1/sessions/"+url.PathEscape(session)+"/files", nil, &r)
}

// LookInside lists the files in a ZIP file of a transfer.
func (c *Client) LookInside(ctx context.Context, session string, file int) ([]zipview.Entry, error) {
	var r struct {
		Files []zipview.Entry `json:"files"`
	}
	return r.Files, c.do(ctx, "GET", fmt.Sprintf("/v1/sessions/%s/files/%d/zip", url.PathEscape(session), file), nil, &r)
}

// FetchMore asks the sender of a partial transfer for more of its files.
func (c *Client) FetchMore(ctx context.Context, session string, ch transfer.Choice) error {
	return c.do(ctx, "POST", "/v1/sessions/"+url.PathEscape(session)+"/fetch", ch, nil)
}

// IssueTicket asks the daemon for a one-time pairing ticket, saving the
// device that uses it as name.
func (c *Client) IssueTicket(ctx context.Context, name string, ttl time.Duration) (engine.IssuedTicket, error) {
	var it engine.IssuedTicket
	return it, c.do(ctx, "POST", "/v1/pair/tickets", map[string]any{"name": name, "ttl_seconds": int(ttl / time.Second)}, &it)
}

// PairTicket pairs with the device that issued ticket.
func (c *Client) PairTicket(ctx context.Context, ticket, name string) (peers.Peer, error) {
	var p peers.Peer
	return p, c.do(ctx, "POST", "/v1/pair", map[string]string{"ticket": ticket, "name": name}, &p)
}

// ReceiveDrop starts receiving a link drop into the receive folder;
// anonymous fetches it on a throwaway identity.
func (c *Client) ReceiveDrop(ctx context.Context, link string, anonymous bool) (DropReceive, error) {
	var d DropReceive
	return d, c.do(ctx, "POST", "/v1/drops/receive", map[string]any{"link": link, "anonymous": anonymous}, &d)
}

// DropReceive reports a drop receive that ReceiveDrop started.
func (c *Client) DropReceive(ctx context.Context, id string) (DropReceive, error) {
	var d DropReceive
	return d, c.do(ctx, "GET", "/v1/drops/receive/"+url.PathEscape(id), nil, &d)
}

// CancelDropReceive stops a drop receive that ReceiveDrop started.
func (c *Client) CancelDropReceive(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/drops/receive/"+url.PathEscape(id), nil, nil)
}

// Visibility says whether unpaired devices see this one now.
func (c *Client) Visibility(ctx context.Context) (engine.Visibility, error) {
	var v engine.Visibility
	return v, c.do(ctx, "GET", "/v1/visibility", nil, &v)
}

// ShowFor shows a hidden device for d (0 hides it again).
func (c *Client) ShowFor(ctx context.Context, d time.Duration) (engine.Visibility, error) {
	var v engine.Visibility
	return v, c.do(ctx, "POST", "/v1/visibility", map[string]int{"seconds": int(d / time.Second)}, &v)
}

// Server returns the rendezvous server the engine uses.
func (c *Client) Server(ctx context.Context) (Server, error) {
	var s Server
	return s, c.do(ctx, "GET", "/v1/server", nil, &s)
}

// UseServer connects the engine to a rendezvous server (once).
func (c *Client) UseServer(ctx context.Context, url, token string) (Server, error) {
	var s Server
	return s, c.do(ctx, "PUT", "/v1/server", map[string]string{"url": url, "token": token}, &s)
}

// JoinCode uses a one-shot code another device shows; anonymous uses it on
// a throwaway identity, which receives what that device sends.
func (c *Client) JoinCode(ctx context.Context, code string, anonymous bool) (peers.Peer, error) {
	var p peers.Peer
	return p, c.do(ctx, "POST", "/v1/codes/join", map[string]any{"code": code, "anonymous": anonymous}, &p)
}

// Send starts a session in the daemon.
func (c *Client) Send(ctx context.Context, req engine.SendRequest) (engine.SessionInfo, error) {
	var i engine.SessionInfo
	return i, c.do(ctx, "POST", "/v1/sessions", req, &i)
}

// Session returns one session.
func (c *Client) Session(ctx context.Context, id string) (engine.SessionInfo, error) {
	var i engine.SessionInfo
	return i, c.do(ctx, "GET", "/v1/sessions/"+id, nil, &i)
}

// Pause pauses a running session.
func (c *Client) Pause(ctx context.Context, id string) (engine.SessionInfo, error) {
	var i engine.SessionInfo
	return i, c.do(ctx, "POST", "/v1/sessions/"+id+"/pause", nil, &i)
}

// SetPriority changes a session's priority (high, normal or low; empty
// leaves it) and, with top, makes it the next of its priority.
func (c *Client) SetPriority(ctx context.Context, id, priority string, top bool) (engine.SessionInfo, error) {
	var i engine.SessionInfo
	return i, c.do(ctx, "PATCH", "/v1/sessions/"+id, map[string]any{"priority": priority, "top": top}, &i)
}

// Forget removes a finished session from the list, or every completed and
// declined one when id is empty.
func (c *Client) Forget(ctx context.Context, id string) error {
	if id != "" {
		id = "/" + id
	}
	return c.do(ctx, "DELETE", "/v1/sessions"+id, nil, nil)
}

// TransferLimits returns how many transfers run at once.
func (c *Client) TransferLimits(ctx context.Context) (engine.TransferLimits, error) {
	var l engine.TransferLimits
	return l, c.do(ctx, "GET", "/v1/limits", nil, &l)
}

// SetTransferLimits changes how many transfers run at once.
func (c *Client) SetTransferLimits(ctx context.Context, l engine.TransferLimits) (engine.TransferLimits, error) {
	return l, c.do(ctx, "PUT", "/v1/limits", l, &l)
}

// About describes the daemon: its version and the features it offers.
type About struct {
	Version      string   `json:"version"`
	Capabilities []string `json:"capabilities"`
}

// About returns the daemon's version and capabilities.
func (c *Client) About(ctx context.Context) (About, error) {
	var i About
	return i, c.do(ctx, "GET", "/v1/version", nil, &i)
}

// Cancel stops a session and deletes its saved state; it cannot be resumed.
func (c *Client) Cancel(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/sessions/"+id+"/cancel", nil, nil)
}

// Resume resumes a paused session in the daemon.
func (c *Client) Resume(ctx context.Context, id string) (engine.SessionInfo, error) {
	var i engine.SessionInfo
	return i, c.do(ctx, "POST", "/v1/sessions/"+id+"/resume", nil, &i)
}

// Events streams session events until ctx is done or the daemon stops;
// the channel is closed then. A slow reader misses events rather than
// holding up the engine.
func (c *Client) Events(ctx context.Context) (<-chan events.Event, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://halyard/v1/events", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	stream := *c.http
	stream.Timeout = 0 // the stream stays open; ctx ends it
	resp, err := stream.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, &StatusError{Code: resp.StatusCode, Message: resp.Status}
	}
	ch := make(chan events.Event, 64)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		dec := json.NewDecoder(resp.Body)
		for {
			var ev events.Event
			if dec.Decode(&ev) != nil {
				return
			}
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

// Wait polls until the session is no longer running.
func (c *Client) Wait(ctx context.Context, id string) (engine.SessionInfo, error) {
	for {
		i, err := c.Session(ctx, id)
		if err != nil || i.State != engine.StateRunning {
			return i, err
		}
		select {
		case <-ctx.Done():
			return i, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Grants lists this device's grants.
func (c *Client) Grants(ctx context.Context) ([]GrantInfo, error) {
	var r struct {
		Grants []GrantInfo `json:"grants"`
	}
	return r.Grants, c.do(ctx, "GET", "/v1/grants", nil, &r)
}

// AddGrant lets a paired device reach a folder.
func (c *Client) AddGrant(ctx context.Context, g GrantRequest) (GrantInfo, error) {
	var v GrantInfo
	return v, c.do(ctx, "POST", "/v1/grants", g, &v)
}

// EditGrant changes a grant's permission and expiry.
func (c *Client) EditGrant(ctx context.Context, id string, write bool, expires *time.Time) (GrantInfo, error) {
	var v GrantInfo
	return v, c.do(ctx, "PATCH", "/v1/grants/"+url.PathEscape(id), GrantRequest{Write: write, Expires: expires}, &v)
}

// RevokeGrant ends a grant now.
func (c *Client) RevokeGrant(ctx context.Context, id string) (GrantInfo, error) {
	var v GrantInfo
	return v, c.do(ctx, "DELETE", "/v1/grants/"+url.PathEscape(id), nil, &v)
}

// Remote runs one operation on another device's shared folder.
func (c *Client) Remote(ctx context.Context, r RemoteRequest) (remotefs.Result, error) {
	var v remotefs.Result
	return v, c.do(ctx, "POST", "/v1/remote", r, &v)
}

// Syncs lists the sync pairs.
func (c *Client) Syncs(ctx context.Context) ([]SyncInfo, error) {
	var out struct {
		Pairs []SyncInfo `json:"pairs"`
	}
	return out.Pairs, c.do(ctx, "GET", "/v1/sync", nil, &out)
}

// AddSync adds a sync pair.
func (c *Client) AddSync(ctx context.Context, req SyncRequest) (SyncInfo, error) {
	var out SyncInfo
	return out, c.do(ctx, "POST", "/v1/sync", req, &out)
}

// EditSync turns a pair on or off or changes its policy.
func (c *Client) EditSync(ctx context.Context, id string, req SyncEdit) (SyncInfo, error) {
	var out SyncInfo
	return out, c.do(ctx, "PATCH", "/v1/sync/"+url.PathEscape(id), req, &out)
}

// SyncFolders lists the folders inside a synced one, to choose from.
func (c *Client) SyncFolders(ctx context.Context, id string) ([]foldersync.Folder, error) {
	var out SyncFolders
	return out.Folders, c.do(ctx, "GET", "/v1/sync/"+url.PathEscape(id)+"/folders", nil, &out)
}

// RemoveSync stops syncing a pair (its files stay).
func (c *Client) RemoveSync(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/sync/"+url.PathEscape(id), nil, nil)
}

// RunSync runs a pair once.
func (c *Client) RunSync(ctx context.Context, id string, o engine.SyncOptions) (foldersync.Result, error) {
	var out foldersync.Result
	return out, c.do(ctx, "POST", "/v1/sync/"+url.PathEscape(id)+"/run", o, &out)
}

// Themes returns the theme store.
func (c *Client) Themes(ctx context.Context) (ThemesView, error) {
	var out ThemesView
	return out, c.do(ctx, "GET", "/v1/themes", nil, &out)
}

// SetThemeSettings changes this device's theme-sync opt-ins.
func (c *Client) SetThemeSettings(ctx context.Context, v themes.Settings) (themes.Settings, error) {
	var out themes.Settings
	return out, c.do(ctx, "PUT", "/v1/themes/settings", v, &out)
}

// PutTheme saves a custom theme's definition.
func (c *Client) PutTheme(ctx context.Context, id string, data json.RawMessage) (themes.Theme, error) {
	var out themes.Theme
	return out, c.do(ctx, "PUT", "/v1/themes/"+url.PathEscape(id), map[string]json.RawMessage{"data": data}, &out)
}

// DeleteTheme deletes a custom theme (on other devices too).
func (c *Client) DeleteTheme(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/themes/"+url.PathEscape(id), nil, nil)
}

// SetActiveTheme records the theme choice.
func (c *Client) SetActiveTheme(ctx context.Context, id string) error {
	return c.do(ctx, "PUT", "/v1/themes/active", map[string]string{"id": id}, nil)
}

// Plugins lists installed plugins.
func (c *Client) Plugins(ctx context.Context) ([]plugin.Info, error) {
	var r PluginList
	return r.Plugins, c.do(ctx, "GET", "/v1/plugins", nil, &r)
}

// InstallPlugin installs the package in dir (an absolute path); it stays off until approved.
func (c *Client) InstallPlugin(ctx context.Context, dir string) (plugin.Info, error) {
	var v plugin.Info
	return v, c.do(ctx, "POST", "/v1/plugins", map[string]string{"dir": dir}, &v)
}

// UpdatePlugin installs a newer version of name from dir.
func (c *Client) UpdatePlugin(ctx context.Context, name, dir string) (plugin.Info, error) {
	var v plugin.Info
	return v, c.do(ctx, "POST", "/v1/plugins/"+url.PathEscape(name)+"/update", map[string]string{"dir": dir}, &v)
}

// ApprovePlugin grants what name asks for and turns it on.
func (c *Client) ApprovePlugin(ctx context.Context, name string) (plugin.Info, error) {
	var v plugin.Info
	return v, c.do(ctx, "POST", "/v1/plugins/"+url.PathEscape(name)+"/approve", nil, &v)
}

// SetPlugin turns name on or off.
func (c *Client) SetPlugin(ctx context.Context, name string, on bool) (plugin.Info, error) {
	var v plugin.Info
	return v, c.do(ctx, "PATCH", "/v1/plugins/"+url.PathEscape(name), map[string]bool{"enabled": on}, &v)
}

// RemovePlugin uninstalls name, with its data.
func (c *Client) RemovePlugin(ctx context.Context, name string) error {
	return c.do(ctx, "DELETE", "/v1/plugins/"+url.PathEscape(name), nil, nil)
}

// Stats returns the device's statistics settings, totals and rows.
func (c *Client) Stats(ctx context.Context) (Stats, error) {
	var s Stats
	return s, c.do(ctx, "GET", "/v1/stats", nil, &s)
}

// SetStatsSettings turns statistics on or off.
func (c *Client) SetStatsSettings(ctx context.Context, s stats.Settings) (stats.Settings, error) {
	var out stats.Settings
	return out, c.do(ctx, "PUT", "/v1/stats/settings", s, &out)
}

// ClearStats deletes every recorded run.
func (c *Client) ClearStats(ctx context.Context) error {
	return c.do(ctx, "DELETE", "/v1/stats", nil, nil)
}
