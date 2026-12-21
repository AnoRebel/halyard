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

var hog [][]byte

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
