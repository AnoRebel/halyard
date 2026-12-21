// Package plugin hosts Halyard plugins: WebAssembly modules (wazero, no
// CGO) that reach the device only through capability-checked host calls.
//
// ABI halyard.plugin/v1. A module exports:
//
//	halyard_abi() i32                 the ABI version it was built for (1)
//	halyard_alloc(size i32) i32       a buffer the host may write a request into
//	halyard_call(ptr, len i32) i64    handle the JSON request {"method","params"};
//	                                  returns ptr<<32|len of the JSON response
//	                                  {"result"} or {"error"}
//
// and may import, from module "halyard":
//
//	host_call(ptr, len i32) i32       run a host method (same JSON shape); returns
//	                                  the response length
//	host_result(ptr i32)              copy that response to ptr
//
// WASI is provided with nothing in it (no directories, environment or
// arguments): modules built with Go's wasip1 target need its imports, and
// it gives them no authority.
package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// ABI is the host ABI this build speaks; ABIVersions are the module
// versions it loads.
const ABI = "halyard.plugin/v1"

var ABIVersions = []int32{1}

// Limits bound one plugin. Zero values take the defaults.
type Limits struct {
	MemoryPages uint32        // 64 KiB pages; default 1024 (64 MiB)
	CallTimeout time.Duration // per call into the plugin; default 5s
	// StreamTimeout bounds a call that streams a file through blob.read or
	// blob.write (storage); default 1h.
	StreamTimeout time.Duration
	MaxMessage    int // largest request or response; default 1 MiB
	// CacheDir keeps compiled code between processes (keyed by the wasm
	// and wazero version); empty compiles on every Load.
	CacheDir string
}

func (l Limits) withDefaults() Limits {
	if l.MemoryPages == 0 {
		l.MemoryPages = 1024
	}
	if l.CallTimeout == 0 {
		l.CallTimeout = 5 * time.Second
	}
	if l.MaxMessage == 0 {
		l.MaxMessage = 1 << 20
	}
	if l.StreamTimeout == 0 {
		l.StreamTimeout = time.Hour
	}
	return l
}

// Fault is a plugin failure (trap, panic, deadline, bad output): the
// plugin is at fault, not the caller. The module is restarted before its
// next call.
type Fault struct {
	Plugin string
	Err    error
}

func (f *Fault) Error() string { return "plugin " + f.Plugin + ": " + f.Err.Error() }
func (f *Fault) Unwrap() error { return f.Err }

// ErrDenied is returned to a plugin calling a host method its approved
// capabilities don't allow.
var ErrDenied = errors.New("denied")

// HostFunc runs a host method for a plugin. Its result is sent back as JSON.
type HostFunc func(ctx context.Context, p *Plugin, params json.RawMessage) (any, error)

// Plugin is one loaded module.
type Plugin struct {
	Name   string
	Caps   Caps
	limits Limits
	host   map[string]HostFunc

	mu      sync.Mutex // a module runs one call at a time
	rt      wazero.Runtime
	cm      wazero.CompiledModule
	mod     api.Module
	pending []byte // host_call response awaiting host_result
	data    string // storage area (set by Store.Load)
	onCall  func(*Plugin, error)
	conns   conns      // host-mediated connections
	blobMu  sync.Mutex // one lent blob at a time
	blob    *blob
}

// Load compiles wasm, checks its ABI version and starts it. host holds the
// host methods it may call (each checks p.Caps itself).
func Load(ctx context.Context, name string, wasm []byte, caps Caps, limits Limits, host map[string]HostFunc) (*Plugin, error) {
	limits = limits.withDefaults()
	cfg := wazero.NewRuntimeConfig().WithMemoryLimitPages(limits.MemoryPages).WithCloseOnContextDone(true)
	if limits.CacheDir != "" {
		if c, err := wazero.NewCompilationCacheWithDir(limits.CacheDir); err == nil {
			cfg = cfg.WithCompilationCache(c)
		}
	}
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	p := &Plugin{Name: name, Caps: caps, limits: limits, host: host, rt: rt}
	fail := func(err error) (*Plugin, error) { rt.Close(ctx); return nil, err }
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return fail(err)
	}
	if _, err := rt.NewHostModuleBuilder("halyard").
		NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(p.hostCall), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).Export("host_call").
		NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(p.hostResult), []api.ValueType{api.ValueTypeI32}, nil).Export("host_result").
		Instantiate(ctx); err != nil {
		return fail(err)
	}
	cm, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return fail(fmt.Errorf("plugin %s: not a WebAssembly module: %w", name, err))
	}
	p.cm = cm
	if len(cm.ExportedMemories()) == 0 {
		return fail(fmt.Errorf("plugin %s: not a Halyard plugin (exports no memory)", name))
	}
	for _, e := range []string{"halyard_abi", "halyard_alloc", "halyard_call"} {
		if _, ok := cm.ExportedFunctions()[e]; !ok {
			return fail(fmt.Errorf("plugin %s: not a Halyard plugin (no %s export; requires %s)", name, e, ABI))
		}
	}
	if err := p.start(ctx); err != nil {
		return fail(err)
	}
	res, err := p.mod.ExportedFunction("halyard_abi").Call(ctx)
	if err != nil {
		return fail(&Fault{name, err})
	}
	if v := api.DecodeI32(res[0]); !supported(v) {
		return fail(fmt.Errorf("plugin %s is built for halyard.plugin/v%d; this Halyard supports %s", name, v, ABI))
	}
	return p, nil
}

func supported(v int32) bool {
	for _, s := range ABIVersions {
		if s == v {
			return true
		}
	}
	return false
}

func (p *Plugin) start(ctx context.Context) error {
	cfg := wazero.NewModuleConfig().WithName("").WithStartFunctions()
	if _, ok := p.cm.ExportedFunctions()["_initialize"]; ok {
		cfg = cfg.WithStartFunctions("_initialize") // a wasip1 reactor (Go -buildmode=c-shared)
	}
	m, err := p.rt.InstantiateModule(ctx, p.cm, cfg)
	if err != nil {
		return &Fault{p.Name, err}
	}
	p.mod = m
	return nil
}

// Close stops the plugin, its connections, and frees its memory.
func (p *Plugin) Close(ctx context.Context) error {
	p.conns.closeAll()
	return p.rt.Close(ctx)
}

// Call sends method and params to the plugin and decodes its result into
// out (if not nil). A *Fault means the plugin failed; an error from the
// plugin's own handler is returned as-is.
func (p *Plugin) Call(ctx context.Context, method string, params, out any) error {
	return p.call(ctx, method, params, out, p.limits.CallTimeout)
}

func (p *Plugin) call(ctx context.Context, method string, params, out any, timeout time.Duration) (err error) {
	if p.onCall != nil {
		defer func() { p.onCall(p, err) }()
	}
	req, err := json.Marshal(struct {
		Method string `json:"method"`
		Params any    `json:"params,omitempty"`
	}{method, params})
	if err != nil {
		return err
	}
	if len(req) > p.limits.MaxMessage {
		return fmt.Errorf("plugin %s: request too large", p.Name)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil || p.mod.IsClosed() {
		if err := p.start(ctx); err != nil {
			return err
		}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := p.roundTrip(cctx, req)
	if err != nil {
		p.mod.Close(ctx) // restart before the next call
		if ctx.Err() != nil {
			return ctx.Err() // the caller gave up, not the plugin's fault
		}
		return &Fault{p.Name, err}
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return &Fault{p.Name, fmt.Errorf("malformed response: %w", err)}
	}
	if r.Error != "" {
		return errors.New(r.Error)
	}
	if out == nil || len(r.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(r.Result, out); err != nil {
		return &Fault{p.Name, fmt.Errorf("malformed result: %w", err)}
	}
	return nil
}

func (p *Plugin) roundTrip(ctx context.Context, req []byte) ([]byte, error) {
	if p.mod.Memory() == nil {
		return nil, errors.New("module has no memory")
	}
	res, err := p.mod.ExportedFunction("halyard_alloc").Call(ctx, api.EncodeI32(int32(len(req))))
	if err != nil {
		return nil, err
	}
	ptr := uint32(res[0])
	if !p.mod.Memory().Write(ptr, req) {
		return nil, errors.New("halyard_alloc returned a buffer outside memory")
	}
	res, err = p.mod.ExportedFunction("halyard_call").Call(ctx, uint64(ptr), uint64(len(req)))
	if err != nil {
		return nil, err
	}
	rp, rl := uint32(res[0]>>32), uint32(res[0])
	if int(rl) > p.limits.MaxMessage {
		return nil, fmt.Errorf("response of %d bytes exceeds %d", rl, p.limits.MaxMessage)
	}
	b, ok := p.mod.Memory().Read(rp, rl)
	if !ok {
		return nil, errors.New("response outside memory")
	}
	return append([]byte(nil), b...), nil
}

// hostCall runs inside a plugin call (p.mu is held).
func (p *Plugin) hostCall(ctx context.Context, m api.Module, stack []uint64) {
	ptr, n := uint32(stack[0]), uint32(stack[1])
	if m.Memory() == nil {
		stack[0] = 0
		return
	}
	resp := func(v any, err error) []byte {
		var b []byte
		if err != nil {
			b, _ = json.Marshal(map[string]string{"error": err.Error()})
		} else if b, err = json.Marshal(map[string]any{"result": v}); err != nil {
			b, _ = json.Marshal(map[string]string{"error": err.Error()})
		}
		return b
	}
	p.pending = func() []byte {
		if int(n) > p.limits.MaxMessage {
			return resp(nil, errors.New("request too large"))
		}
		raw, ok := m.Memory().Read(ptr, n)
		if !ok {
			return resp(nil, errors.New("request outside memory"))
		}
		var req struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return resp(nil, fmt.Errorf("malformed request: %w", err))
		}
		f, ok := p.host[req.Method]
		if !ok {
			return resp(nil, fmt.Errorf("unknown host method %q", req.Method))
		}
		return resp(f(ctx, p, req.Params))
	}()
	stack[0] = api.EncodeI32(int32(len(p.pending)))
}

func (p *Plugin) hostResult(_ context.Context, m api.Module, stack []uint64) {
	if m.Memory() == nil {
		return
	}
	m.Memory().Write(uint32(stack[0]), p.pending)
	p.pending = nil
}
