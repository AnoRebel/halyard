//go:build wasip1

// echo is a transport plugin: echo://host:port is a plain TCP connection
// to host:port, made by the host (net:dial capability). A real transport
// plugin would wrap or tunnel the bytes here; Halyard's own end-to-end
// encryption runs inside either way.
//
// plugin.json capabilities: ["transport:scheme:echo", "net:dial:relay.example.org:9000"]
package main

import (
	"encoding/json"
	"strings"

	"github.com/AnoRebel/halyard/core/pkg/plugin/guest"
)

func main() {}

type conn struct {
	Addr   string `json:"addr,omitempty"`
	Conn   int    `json:"conn,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Max    int    `json:"max,omitempty"`
	WaitMS int    `json:"wait_ms,omitempty"`
	EOF    bool   `json:"eof,omitempty"`
}

// relay forwards a method's params to a host method and returns its result.
func relay(hostMethod string) guest.Handler {
	return func(p json.RawMessage) (any, error) {
		var a, r conn
		if err := json.Unmarshal(p, &a); err != nil {
			return nil, err
		}
		err := guest.Host(hostMethod, a, &r)
		return r, err
	}
}

func init() {
	guest.Handle("dial", func(p json.RawMessage) (any, error) {
		var a, r conn
		if err := json.Unmarshal(p, &a); err != nil {
			return nil, err
		}
		err := guest.Host("net.dial", conn{Addr: strings.TrimPrefix(a.Addr, "echo://")}, &r)
		return r, err
	})
	guest.Handle("send", relay("net.write"))
	guest.Handle("recv", relay("net.read"))
	guest.Handle("close", relay("net.close"))
}
