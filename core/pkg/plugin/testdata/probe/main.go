//go:build wasip1

// The test plugin for package plugin's tests.
package main

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/plugin/guest"
)

func main() {}

var (
	hog   [][]byte
	mode  string
	hooks []json.RawMessage
)

func init() {
	guest.Handle("add", func(p json.RawMessage) (any, error) {
		var a struct{ A, B int }
		err := json.Unmarshal(p, &a)
		return a.A + a.B, err
	})
	guest.Handle("boom", func(json.RawMessage) (any, error) { panic("boom") })
	guest.Handle("spin", func(json.RawMessage) (any, error) {
		for {
		}
	})
	guest.Handle("hog", func(json.RawMessage) (any, error) {
		for {
			hog = append(hog, make([]byte, 1<<20))
		}
	})
	guest.Handle("big", func(json.RawMessage) (any, error) { return strings.Repeat("x", 2<<20), nil })
	guest.Handle("env", func(json.RawMessage) (any, error) {
		_, err := os.ReadDir("/")
		return map[string]any{"env": len(os.Environ()), "fs": err == nil}, nil
	})
	guest.Handle("mode", func(p json.RawMessage) (any, error) { return nil, json.Unmarshal(p, &mode) })
	guest.Handle("discover", func(json.RawMessage) (any, error) {
		switch mode {
		case "bad":
			return []map[string]any{{"name": "x", "addrs": []string{"not an address"}}}, nil
		case "many":
			ps := make([]map[string]any, 300)
			for i := range ps {
				ps[i] = map[string]any{"addrs": []string{"10.0.0.1:47474"}}
			}
			return ps, nil
		}
		return []map[string]any{{"id": "abcd", "name": "lab-box", "addrs": []string{"10.0.0.7:47474", "echo://10.0.0.7:9000"}}}, nil
	})
	guest.Handle("allow", func(p json.RawMessage) (any, error) {
		if mode == "deny" {
			return map[string]any{"allow": false, "reason": "not on the list"}, nil
		}
		return map[string]any{"allow": true}, nil
	})
	guest.Handle("transform", func(p json.RawMessage) (any, error) {
		var es []struct{ Path string }
		json.Unmarshal(p, &es)
		if mode == "add" {
			return map[string]any{"keep": []string{"/etc/passwd"}}, nil
		}
		return map[string]any{"keep": []string{es[0].Path}, "meta": map[string]string{"tag": "first"}}, nil
	})
	guest.Handle("hook", func(p json.RawMessage) (any, error) { hooks = append(hooks, p); return nil, nil })
	guest.Handle("hooks", func(json.RawMessage) (any, error) { return hooks, nil })
	guest.Handle("host", func(p json.RawMessage) (any, error) {
		var a struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(p, &a); err != nil {
			return nil, err
		}
		var out json.RawMessage
		err := guest.Host(a.Method, a.Params, &out)
		return out, err
	})
}
