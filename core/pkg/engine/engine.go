// Package engine is the embeddable Halyard transfer engine. The CLI, the
// daemon, the desktop app, and future mobile apps each create their own
// Engine; there is no package-level state.
package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/chunkcodec"
	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/foldersync"
	"github.com/AnoRebel/halyard/core/pkg/grants"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/peers"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/themes"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

// Config configures an Engine.
type Config struct {
	// StateDir holds identity fallback files, peers, and session state. Required.
	StateDir string
	// FileKeyStore keeps the device key in a 0600 file instead of the OS
	// keychain.
	FileKeyStore bool
	// Transports connect peers, in preference order. Default: loopback
	// (addresses without a prefix) and LAN QUIC ("lan:host:port").
	Transports *transport.Registry
	// Chunking overrides chunk.Default (tests use small chunks).
	Chunking chunk.Params
	// Overlays list overlay peers to probe. Default: Tailscale and NetBird
	// through their CLIs, on PeerPort.
	Overlays []OverlaySource
	// Hidden hides this device for the engine's run, whatever the saved
	// setting says (halyard recv --hidden; see Visibility).
	Hidden bool
	// PeerPort is where Halyard listens on overlay peers (default
	// discovery.DefaultPort).
	PeerPort int
	// AutoResume keeps retrying a recipient with no path until one returns
	// (or the session is paused), instead of failing the session.
	AutoResume bool
	// Plugins are the plugins the engine uses: discovery sources, a
	// "plugin" transport, accept checks, manifest transforms, a receive
	// storage target and session hooks (plugins.go). Nil: the ones
	// installed in StateDir, started by New, audit log in StateDir.
	Plugins *plugin.Manager
	// Anonymous runs the engine on a throwaway identity kept only in memory
	// and in a temporary state folder (created inside StateDir, or the
	// system temp folder when StateDir is empty) that Close removes. Nothing
	// touches the keychain, and installed plugins are not loaded.
	Anonymous bool
	// Stats records finished transfers when the device's stats settings
	// allow it. Nil: the JSON-lines store in StateDir, or, for an anonymous
	// engine, nothing (NewAnonymous passes its device's).
	Stats *stats.Recorder
	// OpenSource opens content:// paths given to send (Android). Nil:
	// everything sent is a path in the file system.
	OpenSource transfer.Opener
}

// Engine is one running instance of the transfer engine.
type Engine struct {
	cfg       Config
	id        identity.Identity
	warning   string
	peers     *peers.Store
	grants    *grants.Store
	syncs     *foldersync.Store
	themes    *themes.Store
	themeKick chan struct{}   // ThemesChanged
	syncKick  chan struct{}   // SyncsChanged
	syncing   map[string]bool // sync pairs running now, either side (sync.go)
	codec     *chunkcodec.Codec
	reg       *transport.Registry
	overlays  []OverlaySource
	probes    probeCache
	bursts    burstLimit // measure/1 speed bursts answered
	measured  measureCache
	hist      *history   // kept test results (measurements.json)
	raw       events.Bus // what sessions emit; track folds it into state
	events    events.Bus // raw events with speed and ETA added, for Events
	mu        sync.Mutex
	sessions  map[string]*session
	requests  map[string]*pending        // received transfers waiting for an answer (receiving.go)
	canceled  map[string]bool            // receives canceled here, refused when the sender reconnects
	lanes     map[string]*laneHost       // running receives that take extra connections, by session ID
	limits    TransferLimits             // queue.go
	looks     map[string]*look           // what to find out when a sender comes back (choose.go)
	choices   map[string]transfer.Choice // what was chosen, with passwords, until a receive ends
	arrivals  int64                      // sessions registered, for the queue's order
	minRun    time.Duration              // see minRun; tests shorten it
	tickets   map[string]*issued         // pairing tickets this device issued, by token (ticket.go)
	closers   []func() error             // rendezvous connection, UDP socket
	rdv       *rendezvous.Client         // set by UseRendezvous; read through rendezvous()
	rdvURL    string
	rdvToken  string                                       // the instance token rdvURL was used with (NewAnonymous)
	rdvUp     chan struct{}                                // closed when rdv is set
	visUntil  time.Time                                    // visible until then while hidden (visibility.go)
	visCh     chan struct{}                                // closed and replaced when visibility may have changed
	announce  func(discovery.Announcement) (func(), error) // nil means mDNS (tests replace it)
	netAddrs  func() []string                              // the device's addresses; nil means localAddrs (tests replace it)
	lock      *os.File                                     // the state directory's lock (statelock.go)
	closeOnce sync.Once                                    // Close may be called more than once
}

// New creates an Engine: it creates StateDir (0700) and loads or creates the
// device identity.
func New(cfg Config) (*Engine, error) {
	if cfg.StateDir == "" && !cfg.Anonymous {
		return nil, errors.New("engine: StateDir is required")
	}
	if cfg.StateDir != "" {
		if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
			return nil, err
		}
	}
	ok := false
	if cfg.Anonymous {
		dir, err := os.MkdirTemp(cfg.StateDir, "halyard-anon-")
		if err != nil {
			return nil, err
		}
		cfg.StateDir = dir
		defer func() {
			if !ok {
				os.RemoveAll(dir)
			}
		}()
	}
	lock, err := lockState(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !ok {
			lock.Close()
		}
	}()
	var l identity.Loaded
	switch {
	case cfg.Anonymous:
		l.Identity = identity.Ephemeral()
	case cfg.FileKeyStore:
		l, err = identity.LoadOrCreateFile(cfg.StateDir)
	default:
		l, err = identity.LoadOrCreate(cfg.StateDir)
	}
	if err != nil {
		return nil, err
	}
	if cfg.Stats == nil && !cfg.Anonymous {
		cfg.Stats = &stats.Recorder{StateDir: cfg.StateDir, Store: stats.OpenJSONL(cfg.StateDir)}
	}
	if cfg.Chunking == (chunk.Params{}) {
		cfg.Chunking = chunk.Default
	}
	codec, err := chunkcodec.New(cfg.Chunking.Max)
	if err != nil {
		return nil, err
	}
	reg := cfg.Transports
	if reg == nil {
		reg = DefaultTransports()
	}
	if cfg.Plugins == nil {
		cfg.Plugins = plugin.NewManager(plugin.OpenStore(cfg.StateDir))
		cfg.Plugins.Logf = plugin.AuditLog(cfg.StateDir)
		cfg.Plugins.Start(context.Background())
	}
	if !reg.Has("plugin") {
		reg.Add(plugin.Transport{Registry: cfg.Plugins.Registry}, DialTimeout)
	}
	overlays := cfg.Overlays
	if overlays == nil {
		overlays = []OverlaySource{discovery.Tailscale{Port: cfg.PeerPort}, discovery.NetBird{Port: cfg.PeerPort}}
	}
	e := &Engine{cfg: cfg, id: l.Identity, warning: l.Warning, peers: peers.Open(cfg.StateDir), grants: grants.Open(cfg.StateDir), syncs: foldersync.Open(cfg.StateDir), themes: themes.Open(cfg.StateDir), hist: openHistory(cfg.StateDir), themeKick: make(chan struct{}, 1), syncKick: make(chan struct{}, 1), syncing: map[string]bool{},
		codec: codec, reg: reg, overlays: overlays, sessions: map[string]*session{}, requests: map[string]*pending{}, looks: map[string]*look{}, choices: map[string]transfer.Choice{}, lanes: map[string]*laneHost{}, minRun: minRun, tickets: map[string]*issued{}, rdvUp: make(chan struct{}), visCh: make(chan struct{}), lock: lock}
	ok = true
	e.closers = append(e.closers, func() error { cfg.Plugins.Stop(context.Background()); return nil })
	e.limits = e.TransferLimits()
	e.raw.Handle = e.track
	return e, nil
}

// Close stops background work. Running sessions are cancelled and stay
// resumable.
func (e *Engine) Close() error {
	e.mu.Lock()
	var ending []*session
	for _, s := range e.sessions {
		if s.cancel != nil {
			s.cancel()
			ending = append(ending, s)
		}
	}
	closers := e.closers
	e.mu.Unlock()
	for _, c := range closers {
		c()
	}
	// Sessions save where they stopped: let them, before the state directory
	// is given up (or, for an anonymous engine, deleted).
	late := time.After(closeWait)
	for _, s := range ending {
		select {
		case <-s.done:
		case <-late:
			late = nil
		}
		if late == nil {
			break
		}
	}
	e.closeOnce.Do(func() {
		e.lock.Close()
		if e.cfg.Anonymous {
			os.RemoveAll(e.cfg.StateDir)
		}
	})
	return nil
}

// Anonymous reports whether the engine runs on a throwaway identity.
func (e *Engine) Anonymous() bool { return e.cfg.Anonymous }

// StateDir returns the directory the Engine keeps its state in.
func (e *Engine) StateDir() string { return e.cfg.StateDir }

// Identity returns this device's identity.
func (e *Engine) Identity() identity.Identity { return e.id }

// IdentityWarning is non-empty when the device key could not go to the OS
// keychain; show it to the user once.
func (e *Engine) IdentityWarning() string { return e.warning }

// Paired is the paired-device store.
func (e *Engine) Paired() *peers.Store { return e.peers }

// closeWait bounds how long Close waits for stopped sessions to end.
const closeWait = 3 * time.Second

// DialTimeout bounds each dial attempt of the default transports.
const DialTimeout = 10 * time.Second

// DefaultTransports returns loopback, LAN QUIC, and QUIC over Tailscale and
// NetBird addresses.
func DefaultTransports() *transport.Registry {
	r := &transport.Registry{}
	r.Add(transport.Loopback{}, DialTimeout)
	r.Add(transport.NewQUIC("lan"), DialTimeout)
	r.Add(transport.NewQUIC("tailscale"), DialTimeout) // QUIC to tailnet addresses
	r.Add(transport.NewQUIC("netbird"), DialTimeout)
	return r
}

// Transports returns the transport registry.
func (e *Engine) Transports() *transport.Registry { return e.reg }

// Endpoint parses "transport:addr"; an address without a known transport
// prefix belongs to the first registered transport (loopback by default).
func (e *Engine) Endpoint(s string) transport.Endpoint {
	def := ""
	if ts := e.reg.Transports(); len(ts) > 0 {
		def = ts[0].Name()
	}
	return transport.ParseEndpoint(s, def, e.reg.Has)
}

// Listener is a net.Listener that knows its transport.
type Listener struct {
	net.Listener
	Transport transport.Transport
}

// Listen listens on addr ("transport:addr", see Endpoint).
func (e *Engine) Listen(ctx context.Context, addr string) (*Listener, error) {
	ep := e.Endpoint(addr)
	tr, ok := e.reg.Get(ep.Transport)
	if !ok {
		return nil, fmt.Errorf("unknown transport %q", ep.Transport)
	}
	ln, err := tr.Listen(ctx, ep.Addr)
	if err != nil {
		return nil, err
	}
	return &Listener{ln, tr}, nil
}

// dial connects to addr, refusing transports the mode may not use (relays
// for non-e2e sessions).
func (e *Engine) dial(ctx context.Context, addr string, mode secure.Mode) (net.Conn, transport.Transport, error) {
	conn, tr, attempts, err := e.dialAny(ctx, []string{addr}, mode)
	if err != nil && len(attempts) > 0 && attempts[len(attempts)-1].Error != "" {
		return nil, nil, fmt.Errorf("%s", attempts[len(attempts)-1].Error)
	}
	return conn, tr, err
}

// dialAny tries addrs in transport preference order (direct before punched
// before relay), each attempt bounded by its transport's timeout, and
// returns every attempt made.
func (e *Engine) dialAny(ctx context.Context, addrs []string, mode secure.Mode) (net.Conn, transport.Transport, []transport.Attempt, error) {
	eps := make([]transport.Endpoint, len(addrs))
	for i, a := range addrs {
		eps[i] = e.Endpoint(a)
	}
	return e.reg.Dial(ctx, eps, func(t transport.Transport) error { return mode.CheckPath(t.Relay()) })
}

// candidates lists where to look for a peer without an explicit address:
// its saved addresses, then every device-addressed transport (punch, relay).
// Without a saved address (this device showed the pairing link, so the other
// one dialed) it looks for the peer on the LAN and the overlays first.
func (e *Engine) candidates(ctx context.Context, p peers.Peer) []string {
	addrs := append([]string(nil), p.Addrs...)
	if len(addrs) == 1 && strings.HasPrefix(addrs[0], rendezvous.TransportWebRTC+":") {
		return addrs // a browser (from a code exchange): it takes nothing else
	}
	if len(addrs) == 0 {
		addrs = e.lookUp(ctx, p.ID) // nothing found: the fallbacks below
	}
	for _, t := range e.reg.Transports() {
		if d, ok := t.(transport.ByDevice); ok && d.ByDevice() {
			addrs = append(addrs, t.Name()+":"+p.ID)
		}
	}
	if len(addrs) == 0 {
		addrs = []string{DefaultAddr}
	}
	return addrs
}

// lookUp finds a device's addresses on the LAN and the overlays.
func (e *Engine) lookUp(ctx context.Context, id string) (addrs []string) {
	vs, _ := e.Peers(ctx, PeersOptions{})
	for _, v := range vs {
		if v.ID == id {
			for _, ep := range v.Endpoints {
				addrs = append(addrs, ep.String())
			}
		}
	}
	return addrs
}

// Events subscribes to session events. Call stop when done.
func (e *Engine) Events(buffer int) (<-chan events.Event, func()) { return e.events.Subscribe(buffer) }

// ctx helper for sessions run in the background.
func detach(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(context.WithoutCancel(ctx))
}
