package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/daemon"
	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/foldersync"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/themes"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Service is what the window may call. It is created before the engine
// starts, so a failure to start (another Halyard holding the state, say)
// shows in the window instead of keeping it from opening.
type Service struct {
	core *Core
	err  error

	mu        sync.Mutex
	open      transfer.Opener                  // opens content:// paths (Android)
	pick      func() ([]string, error)         // the file dialog
	folder    func(dir string) (string, error) // the folder dialog
	serverErr string                           // why connecting to the saved server failed (server.go)
}

// NewService makes the service without its core: StartService starts that,
// once it is sure this is the only copy of the app. A second copy that has
// yet to notice would hold the state directory, and leave this one without.
func NewService(cfg engine.Config) *Service {
	return &Service{err: errNotStarted, open: cfg.OpenSource, pick: pickFiles, folder: pickFolder}
}

// StartService starts the core for stateDir. Call it before the app runs.
func StartService(s *Service, stateDir string, cfg engine.Config) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if s.core, s.err = Start(ctx, stateDir, cfg); s.err == nil {
		go s.connectSaved()
	}
}

// UsePickers replaces the system's file and folder dialogs. Call it before the
// app runs.
func UsePickers(s *Service, pick func() ([]string, error), folder func(dir string) (string, error)) {
	s.pick, s.folder = pick, folder
}

// Status says how the app reaches its engine.
type Status struct {
	Mode     string `json:"mode"` // attached | in-process | "" when not started
	StateDir string `json:"stateDir"`
	Error    string `json:"error,omitempty"`
	// ReceiveError says why this app is not receiving (in-process only).
	ReceiveError string `json:"receiveError,omitempty"`
}

// Status reports the mode, or why the engine did not start.
func (s *Service) Status() Status {
	if s.err != nil {
		return Status{Error: s.err.Error()}
	}
	return Status{Mode: s.core.Mode, StateDir: s.core.StateDir, ReceiveError: s.core.ReceiveError()}
}

var errNotStarted = errors.New("the transfer engine did not start")

func (s *Service) ready() error {
	if s.core == nil {
		return errNotStarted
	}
	return nil
}

// Sessions lists sessions (running, paused, and resumable).
func (s *Service) Sessions(ctx context.Context) ([]engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Sessions(ctx)
}

// Pause pauses a session.
func (s *Service) Pause(ctx context.Context, id string) (engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return engine.SessionInfo{}, err
	}
	return s.core.Pause(ctx, id)
}

// Resume resumes a session.
func (s *Service) Resume(ctx context.Context, id string) (engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return engine.SessionInfo{}, err
	}
	return s.core.Resume(ctx, id)
}

// Capabilities lists the features the core offers (it may be an older
// halyard daemon); the UI shows a feature's screens only when listed.
func (s *Service) Capabilities(ctx context.Context) ([]string, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	a, err := s.core.About(ctx)
	return a.Capabilities, err
}

// Cancel stops a session and deletes what it saved; it cannot be resumed.
func (s *Service) Cancel(ctx context.Context, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Cancel(ctx, id)
}

// Peers lists paired and discovered devices with where each was found, and
// each paired device's connections, measured as the user's settings say:
// latency while listing, and a speed test too.
func (s *Service) Peers(ctx context.Context, latency, speed bool) ([]engine.PeerConnections, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Peers(ctx, daemon.PeersQuery{NoLatency: !latency, Speed: speed})
}

// SavedPeers lists the paired devices with a saved address, at once: it looks
// for nothing. Peers finds the rest.
func (s *Service) SavedPeers(ctx context.Context) ([]engine.PeerConnections, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Peers(ctx, daemon.PeersQuery{Sources: []string{discovery.SourceManual}, NoLatency: true})
}

// TestPeer measures a paired device's connection (or all of them when
// connection is ""): latency and a speed test.
func (s *Service) TestPeer(ctx context.Context, peer, connection string) ([]engine.ConnectionResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.TestPeer(ctx, peer, connection, true)
}

// PeerHistory returns a paired device's kept latency and speed results,
// oldest first.
func (s *Service) PeerHistory(ctx context.Context, peer string) ([]engine.HistoryEntry, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.PeerHistory(ctx, peer)
}

// RemovePeer unpairs a device: its grants are revoked, its sync pairs and
// test history removed.
func (s *Service) RemovePeer(ctx context.Context, peer string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.RemovePeer(ctx, peer)
}

// SendInput is what the Send panel asks for: files or text, to one or more
// devices (names or IDs), in an encryption mode.
type SendInput struct {
	Paths []string `json:"paths"`
	// Names sends some of Paths under another name (path → name).
	Names map[string]string `json:"names,omitempty"`
	Text  string            `json:"text"`
	To    []string          `json:"to"`
	Mode  string            `json:"mode"` // e2e (default) | transport | none
	// Unencrypted must be set to send with mode none: the window asks first.
	Unencrypted bool   `json:"unencrypted"`
	Priority    string `json:"priority,omitempty"` // high | normal (default) | low
	// Via names the connection to use for a recipient (peer ID → connection
	// name, as Peers lists them); a recipient not in it is reached automatically.
	Via map[string]string `json:"via,omitempty"`
	// Wait keeps trying a device that can't be reached until it is back.
	Wait bool `json:"wait,omitempty"`
}

var errUnconfirmed = errors.New("sending without encryption needs confirmation")

// Send starts a session; it shows in Sessions like any other.
func (s *Service) Send(ctx context.Context, in SendInput) (engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return engine.SessionInfo{}, err
	}
	if in.Mode == "none" && !in.Unencrypted {
		return engine.SessionInfo{}, errUnconfirmed
	}
	req := engine.SendRequest{Paths: in.Paths, Names: in.Names, Text: in.Text, Mode: in.Mode, Priority: in.Priority, Wait: in.Wait}
	for _, p := range in.To {
		req.To = append(req.To, engine.Target{Peer: p, Via: in.Via[p]})
	}
	return s.core.Send(ctx, req)
}

// Size is the total size of files and folders, for the estimate before sending.
func (s *Service) Size(paths []string) (int64, error) {
	return s.open.Size(paths)
}

// PickFiles opens the system's file dialog; empty when cancelled.
func (s *Service) PickFiles() ([]string, error) { return s.pick() }

func pickFiles() ([]string, error) {
	return application.Get().Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(true).
		PromptForMultipleSelection()
}

// ReceiveSettings says where received transfers go and when to ask.
func (s *Service) ReceiveSettings(ctx context.Context) (engine.ReceiveSettings, error) {
	if err := s.ready(); err != nil {
		return engine.ReceiveSettings{}, err
	}
	return s.core.Client.ReceiveSettings(ctx)
}

// SetReceiveSettings saves them; an empty Dest is the default folder.
func (s *Service) SetReceiveSettings(ctx context.Context, in engine.ReceiveSettings) (engine.ReceiveSettings, error) {
	if err := s.ready(); err != nil {
		return engine.ReceiveSettings{}, err
	}
	return s.core.Client.SetReceiveSettings(ctx, in)
}

// ChooseFolder opens the system's folder dialog at dir; empty when cancelled.
func (s *Service) ChooseFolder(dir string) (string, error) { return s.folder(dir) }

func pickFolder(dir string) (string, error) {
	return application.Get().Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		CanCreateDirectories(true).
		SetDirectory(dir).
		PromptForSingleSelection()
}

// Requests lists received transfers waiting for an answer.
func (s *Service) Requests(ctx context.Context) ([]engine.Request, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Client.Requests(ctx)
}

// Answer accepts or declines one.
func (s *Service) Answer(ctx context.Context, session string, accept bool) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.Answer(ctx, session, accept)
}

// AnswerChoice accepts only some files of one.
func (s *Service) AnswerChoice(ctx context.Context, session string, c transfer.Choice) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.AnswerChoice(ctx, session, c)
}

// Files lists the files of a waiting, unfinished or partial received transfer.
func (s *Service) Files(ctx context.Context, session string) ([]engine.SessionFile, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Client.Files(ctx, session)
}

// LookInside lists the files in a ZIP file of one.
func (s *Service) LookInside(ctx context.Context, session string, file int) ([]zipview.Entry, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Client.LookInside(ctx, session, file)
}

// FetchMore gets more files of a partial transfer from its sender.
func (s *Service) FetchMore(ctx context.Context, session string, c transfer.Choice) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.FetchMore(ctx, session, c)
}

// SetPriority changes a session's priority ("" keeps it), or with top makes a
// waiting one the next of its priority.
func (s *Service) SetPriority(ctx context.Context, id, priority string, top bool) (engine.SessionInfo, error) {
	if err := s.ready(); err != nil {
		return engine.SessionInfo{}, err
	}
	return s.core.Client.SetPriority(ctx, id, priority, top)
}

// Forget takes a finished session off the list, or all of them with "".
func (s *Service) Forget(ctx context.Context, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.Forget(ctx, id)
}

// TransferLimits says how many transfers run at once.
func (s *Service) TransferLimits(ctx context.Context) (engine.TransferLimits, error) {
	if err := s.ready(); err != nil {
		return engine.TransferLimits{}, err
	}
	return s.core.Client.TransferLimits(ctx)
}

// SetTransferLimits changes them; 0 is no limit.
func (s *Service) SetTransferLimits(ctx context.Context, l engine.TransferLimits) (engine.TransferLimits, error) {
	if err := s.ready(); err != nil {
		return engine.TransferLimits{}, err
	}
	return s.core.Client.SetTransferLimits(ctx, l)
}

// IssueTicket creates a one-time pairing ticket for this device, valid for
// ten minutes, saving the device that uses it as name.
func (s *Service) IssueTicket(ctx context.Context, name string) (engine.IssuedTicket, error) {
	if err := s.ready(); err != nil {
		return engine.IssuedTicket{}, err
	}
	return s.core.Client.IssueTicket(ctx, name, 10*time.Minute)
}

// WaitPaired waits until a device uses a ticket this device issued and
// returns its ID. Cancelling the call stops waiting.
func (s *Service) WaitPaired(ctx context.Context) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	evs, err := s.core.Client.Events(ctx)
	if err != nil {
		return "", err
	}
	for ev := range evs {
		if ev.Kind == events.Paired {
			return ev.Peer, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", errors.New("the engine stopped before the other device paired")
}

// PairTicket pairs with the device that issued ticket (its text or link).
func (s *Service) PairTicket(ctx context.Context, ticket, name string) (peers.Peer, error) {
	if err := s.ready(); err != nil {
		return peers.Peer{}, err
	}
	return s.core.Client.PairTicket(ctx, strings.TrimSpace(ticket), strings.TrimSpace(name))
}

// Core is the running core, or nil if it didn't start.
func (s *Service) Core() *Core { return s.core }

// Close stops an in-process engine; called when the app quits.
func (s *Service) Close() {
	if s.core != nil {
		s.core.Close()
	}
}

// Visibility says whether devices that aren't paired see this one now.
func (s *Service) Visibility(ctx context.Context) (engine.Visibility, error) {
	if err := s.ready(); err != nil {
		return engine.Visibility{}, err
	}
	return s.core.Client.Visibility(ctx)
}

// ShowFor shows a hidden device for minutes (0 hides it again).
func (s *Service) ShowFor(ctx context.Context, minutes int) (engine.Visibility, error) {
	if err := s.ready(); err != nil {
		return engine.Visibility{}, err
	}
	return s.core.Client.ShowFor(ctx, time.Duration(minutes)*time.Minute)
}

// ReceiveDrop starts receiving a link drop into the receive folder; follow
// it with DropReceive. anonymous fetches it on a throwaway identity.
func (s *Service) ReceiveDrop(ctx context.Context, link string, anonymous bool) (daemon.DropReceive, error) {
	if err := s.ready(); err != nil {
		return daemon.DropReceive{}, err
	}
	return s.core.Client.ReceiveDrop(ctx, strings.TrimSpace(link), anonymous)
}

// DropReceive reports a drop receive that ReceiveDrop started.
func (s *Service) DropReceive(ctx context.Context, id string) (daemon.DropReceive, error) {
	if err := s.ready(); err != nil {
		return daemon.DropReceive{}, err
	}
	return s.core.Client.DropReceive(ctx, id)
}

// CancelDrop stops a drop receive that ReceiveDrop started.
func (s *Service) CancelDrop(ctx context.Context, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.CancelDropReceive(ctx, id)
}

// OpenFolder shows a folder in the system's file manager.
func (s *Service) OpenFolder(dir string) error {
	return application.Get().Env.OpenFileManager(dir, false)
}

// Themes returns the synced themes and this device's theme-sync settings.
func (s *Service) Themes(ctx context.Context) (daemon.ThemesView, error) {
	if err := s.ready(); err != nil {
		return daemon.ThemesView{}, err
	}
	return s.core.Client.Themes(ctx)
}

// SetThemeSettings turns theme sync (and theme-choice sync) on or off.
func (s *Service) SetThemeSettings(ctx context.Context, v themes.Settings) (themes.Settings, error) {
	if err := s.ready(); err != nil {
		return v, err
	}
	return s.core.Client.SetThemeSettings(ctx, v)
}

// PutTheme saves a custom theme's definition for syncing.
func (s *Service) PutTheme(ctx context.Context, id string, data json.RawMessage) error {
	if err := s.ready(); err != nil {
		return err
	}
	_, err := s.core.Client.PutTheme(ctx, id, data)
	return err
}

// DeleteTheme deletes a custom theme, on the other devices too.
func (s *Service) DeleteTheme(ctx context.Context, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.DeleteTheme(ctx, id)
}

// SetActiveTheme records the theme choice (synced where both opt in).
func (s *Service) SetActiveTheme(ctx context.Context, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.SetActiveTheme(ctx, id)
}

// Grants lists the folders this device lets paired devices reach.
func (s *Service) Grants(ctx context.Context) ([]daemon.GrantInfo, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Client.Grants(ctx)
}

// AddGrant lets a paired device reach a folder (read-only unless write).
func (s *Service) AddGrant(ctx context.Context, g daemon.GrantRequest) (daemon.GrantInfo, error) {
	if err := s.ready(); err != nil {
		return daemon.GrantInfo{}, err
	}
	return s.core.Client.AddGrant(ctx, g)
}

// EditGrant changes a grant's write permission and expiry (nil: never).
func (s *Service) EditGrant(ctx context.Context, id string, write bool, expires *time.Time) (daemon.GrantInfo, error) {
	if err := s.ready(); err != nil {
		return daemon.GrantInfo{}, err
	}
	return s.core.Client.EditGrant(ctx, id, write, expires)
}

// RevokeGrant ends a grant now.
func (s *Service) RevokeGrant(ctx context.Context, id string) (daemon.GrantInfo, error) {
	if err := s.ready(); err != nil {
		return daemon.GrantInfo{}, err
	}
	return s.core.Client.RevokeGrant(ctx, id)
}

// Plugins lists installed plugins: state, capabilities, publisher.
func (s *Service) Plugins(ctx context.Context) ([]plugin.Info, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Client.Plugins(ctx)
}

// InstallPlugin installs the plugin package in dir; it stays off until approved.
func (s *Service) InstallPlugin(ctx context.Context, dir string) (plugin.Info, error) {
	if err := s.ready(); err != nil {
		return plugin.Info{}, err
	}
	return s.core.Client.InstallPlugin(ctx, dir)
}

// UpdatePlugin installs a newer version of name from dir.
func (s *Service) UpdatePlugin(ctx context.Context, name, dir string) (plugin.Info, error) {
	if err := s.ready(); err != nil {
		return plugin.Info{}, err
	}
	return s.core.Client.UpdatePlugin(ctx, name, dir)
}

// ApprovePlugin allows what name asks for and turns it on.
func (s *Service) ApprovePlugin(ctx context.Context, name string) (plugin.Info, error) {
	if err := s.ready(); err != nil {
		return plugin.Info{}, err
	}
	return s.core.Client.ApprovePlugin(ctx, name)
}

// SetPlugin turns name on or off.
func (s *Service) SetPlugin(ctx context.Context, name string, on bool) (plugin.Info, error) {
	if err := s.ready(); err != nil {
		return plugin.Info{}, err
	}
	return s.core.Client.SetPlugin(ctx, name, on)
}

// RemovePlugin uninstalls name with its data.
func (s *Service) RemovePlugin(ctx context.Context, name string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.RemovePlugin(ctx, name)
}

// Syncs lists the folder sync pairs with their last runs.
func (s *Service) Syncs(ctx context.Context) ([]daemon.SyncInfo, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Client.Syncs(ctx)
}

// AddSync syncs a folder with a paired device (id: join its pair).
func (s *Service) AddSync(ctx context.Context, req daemon.SyncRequest) (daemon.SyncInfo, error) {
	if err := s.ready(); err != nil {
		return daemon.SyncInfo{}, err
	}
	return s.core.Client.AddSync(ctx, req)
}

// EditSync turns a pair on or off or changes its policy.
func (s *Service) EditSync(ctx context.Context, id string, req daemon.SyncEdit) (daemon.SyncInfo, error) {
	if err := s.ready(); err != nil {
		return daemon.SyncInfo{}, err
	}
	return s.core.Client.EditSync(ctx, id, req)
}

// SyncFolders lists the folders inside a synced one, to choose from.
func (s *Service) SyncFolders(ctx context.Context, id string) ([]foldersync.Folder, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core.Client.SyncFolders(ctx, id)
}

// RemoveSync stops syncing a pair; its files stay.
func (s *Service) RemoveSync(ctx context.Context, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.RemoveSync(ctx, id)
}

// RunSync syncs a pair now; a dry run changes nothing.
func (s *Service) RunSync(ctx context.Context, id string, dryRun bool) (foldersync.Result, error) {
	if err := s.ready(); err != nil {
		return foldersync.Result{}, err
	}
	return s.core.Client.RunSync(ctx, id, engine.SyncOptions{DryRun: dryRun})
}

// Stats returns this device's statistics: settings, totals and every run.
func (s *Service) Stats(ctx context.Context) (daemon.Stats, error) {
	if err := s.ready(); err != nil {
		return daemon.Stats{}, err
	}
	return s.core.Client.Stats(ctx)
}

// SetStatsSettings turns statistics (and counting anonymous runs) on or off.
func (s *Service) SetStatsSettings(ctx context.Context, set stats.Settings) (stats.Settings, error) {
	if err := s.ready(); err != nil {
		return stats.Settings{}, err
	}
	return s.core.Client.SetStatsSettings(ctx, set)
}

// ClearStats deletes every recorded run.
func (s *Service) ClearStats(ctx context.Context) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core.Client.ClearStats(ctx)
}

// ExportStats asks where to save, then writes every recorded run there as
// csv or json. It returns the file written, or "" when the user cancelled.
func (s *Service) ExportStats(ctx context.Context, format string) (string, error) {
	if format != "csv" && format != "json" {
		return "", fmt.Errorf("format must be csv or json, not %q", format)
	}
	if err := s.ready(); err != nil {
		return "", err
	}
	v, err := s.core.Client.Stats(ctx)
	if err != nil {
		return "", err
	}
	path, err := application.Get().Dialog.SaveFile().
		SetFilename("halyard-statistics-"+time.Now().Format("2006-01-02")+"."+format).
		AddFilter(strings.ToUpper(format), "*."+format).
		CanCreateDirectories(true).
		PromptForSingleSelection()
	if err != nil || path == "" {
		return "", err
	}
	return path, writeStats(path, format, v.Rows)
}

// writeStats writes rows to path as csv or json.
func writeStats(path, format string, rows []stats.Row) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if format == "csv" {
		err = stats.WriteCSV(f, rows)
	} else {
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		err = enc.Encode(rows)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
