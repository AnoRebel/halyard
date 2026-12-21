//go:build wasip1

// The hub's test plugin: an auth check and a drop store kept in the
// plugin's own storage.
package main

import (
	"encoding/json"

	"github.com/AnoRebel/halyard/core/pkg/plugin/guest"
)

func main() {}

var deny []string

type kv struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key,omitempty"`
	Value     []byte `json:"value,omitempty"`
}

func init() {
	guest.Handle("deny", func(p json.RawMessage) (any, error) { return nil, json.Unmarshal(p, &deny) })
	guest.Handle("allow", func(p json.RawMessage) (any, error) {
		var r struct{ Where, Device string }
		json.Unmarshal(p, &r)
		for _, d := range deny {
			if d == r.Device {
				return map[string]any{"allow": false, "reason": "not invited"}, nil
			}
		}
		return map[string]any{"allow": r.Where == "server"}, nil
	})
	guest.Handle("put", func(p json.RawMessage) (any, error) {
		var r struct{ ID string }
		json.Unmarshal(p, &r)
		var data []byte
		for {
			var b struct {
				Data []byte
				EOF  bool
			}
			if err := guest.Host("blob.read", map[string]any{"offset": len(data), "length": 64 << 10}, &b); err != nil {
				return nil, err
			}
			data = append(data, b.Data...)
			if b.EOF {
				break
			}
		}
		return nil, guest.Host("storage.put", kv{Namespace: "drops", Key: r.ID, Value: data}, nil)
	})
	guest.Handle("get", func(p json.RawMessage) (any, error) {
		var r struct {
			ID     string
			Offset int
		}
		json.Unmarshal(p, &r)
		var got kv
		if err := guest.Host("storage.get", kv{Namespace: "drops", Key: r.ID}, &got); err != nil {
			return nil, err
		}
		for off := r.Offset; off < len(got.Value); off += 32 << 10 {
			if err := guest.Host("blob.write", map[string]any{"data": got.Value[off:min(off+32<<10, len(got.Value))]}, nil); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	guest.Handle("delete", func(p json.RawMessage) (any, error) {
		var r struct{ ID string }
		json.Unmarshal(p, &r)
		return nil, guest.Host("storage.delete", kv{Namespace: "drops", Key: r.ID}, nil)
	})
	guest.Handle("count", func(json.RawMessage) (any, error) {
		var keys []string
		err := guest.Host("storage.list", kv{Namespace: "drops"}, &keys)
		return len(keys), err
	})
}
