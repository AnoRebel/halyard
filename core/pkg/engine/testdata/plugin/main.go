//go:build wasip1

// The engine's test plugin: one of each extension point, driven by a
// config set with "config".
package main

import (
	"encoding/json"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/plugin/guest"
)

func main() {}

var (
	cfg struct {
		Peers    []map[string]any `json:"peers"`
		Deny     []string         `json:"deny"`
		StoreDir string           `json:"store_dir"`
	}
	hooks []json.RawMessage
)

type netArgs struct {
	Addr   string `json:"addr,omitempty"`
	Conn   int    `json:"conn,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Max    int    `json:"max,omitempty"`
	WaitMS int    `json:"wait_ms,omitempty"`
	EOF    bool   `json:"eof,omitempty"`
}

func init() {
	guest.Handle("config", func(p json.RawMessage) (any, error) { return nil, json.Unmarshal(p, &cfg) })
	guest.Handle("discover", func(json.RawMessage) (any, error) { return cfg.Peers, nil })
	guest.Handle("allow", func(p json.RawMessage) (any, error) {
		var r struct{ Device string }
		json.Unmarshal(p, &r)
		for _, d := range cfg.Deny {
			if d == r.Device {
				return map[string]any{"allow": false, "reason": "on the deny list"}, nil
			}
		}
		return map[string]any{"allow": true}, nil
	})
	guest.Handle("transform", func(p json.RawMessage) (any, error) {
		var es []struct{ Path string }
		json.Unmarshal(p, &es)
		keep := []string{}
		for _, e := range es {
			if !strings.HasSuffix(e.Path, ".tmp") {
				keep = append(keep, e.Path)
			}
		}
		return map[string]any{"keep": keep, "meta": map[string]string{"via": "plugin"}}, nil
	})
	guest.Handle("hook", func(p json.RawMessage) (any, error) { hooks = append(hooks, p); return nil, nil })
	guest.Handle("hooks", func(json.RawMessage) (any, error) { return hooks, nil })
	guest.Handle("store", func(p json.RawMessage) (any, error) {
		var r struct{ Name string }
		json.Unmarshal(p, &r)
		var data []byte
		for off := 0; ; {
			var b struct {
				Data []byte
				EOF  bool
			}
			if err := guest.Host("blob.read", map[string]any{"offset": off, "length": 64 << 10}, &b); err != nil {
				return nil, err
			}
			data, off = append(data, b.Data...), off+len(b.Data)
			if b.EOF {
				break
			}
		}
		return nil, guest.Host("fs.write", map[string]any{"path": cfg.StoreDir + "/" + r.Name, "data": data}, nil)
	})
	// An echo transport: echo://host:port is plain TCP to host:port.
	guest.Handle("dial", func(p json.RawMessage) (any, error) {
		var a netArgs
		json.Unmarshal(p, &a)
		var r netArgs
		err := guest.Host("net.dial", netArgs{Addr: strings.TrimPrefix(a.Addr, "echo://")}, &r)
		return r, err
	})
	guest.Handle("send", func(p json.RawMessage) (any, error) {
		var a netArgs
		json.Unmarshal(p, &a)
		return nil, guest.Host("net.write", a, nil)
	})
	guest.Handle("recv", func(p json.RawMessage) (any, error) {
		var a, r netArgs
		json.Unmarshal(p, &a)
		err := guest.Host("net.read", a, &r)
		return r, err
	})
	guest.Handle("close", func(p json.RawMessage) (any, error) {
		var a netArgs
		json.Unmarshal(p, &a)
		return nil, guest.Host("net.close", a, nil)
	})
}
