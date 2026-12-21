package remotefs

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/AnoRebel/halyard/core/pkg/grants"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
)

// Protocol: after the session handshake (session ID "fs/1:<hex>" for remote
// directory access), the client sends one request and reads its answer,
// any number of times. Control frames are wire messages; file contents are
// wire chunk frames whose index counts the chunks sent in that direction,
// sealed with that direction's key in e2e mode.
//
//	roots  {}                                  -> roots {roots}
//	list   {grant, path}                       -> list {entries}
//	stat   {grant, path}                       -> stat {entry}
//	read   {grant, path}                       -> file {entry, chunks}; need {idx} -> chunks..., end {}
//	write  {grant, path, entry, chunks, over}  -> need {idx}; chunks... -> ok {entry}
//	mkdir / remove / rename {grant, path, to}  -> ok {}
//
// Any request can be answered with error {code, message}.

// Root is a grant as the remote device sees it.
type Root struct {
	Grant   string `json:"grant"`
	Name    string `json:"name"`
	Write   bool   `json:"write,omitempty"`
	Expires int64  `json:"expires,omitempty"` // unix seconds
}

type req struct {
	Grant     string           `json:"grant,omitempty"`
	Path      string           `json:"path,omitempty"`
	To        string           `json:"to,omitempty"`
	Entry     Entry            `json:"entry,omitzero"`
	Chunks    []manifest.Chunk `json:"chunks,omitempty"`
	Overwrite bool             `json:"overwrite,omitempty"`
	Extra     json.RawMessage  `json:"extra,omitempty"` // a Custom request's body
}

type fileMsg struct {
	Entry  Entry            `json:"entry"`
	Chunks []manifest.Chunk `json:"chunks"`
}

type needMsg struct {
	Idx []int `json:"idx"`
}

type errMsg struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// More errors a request can end in.
var (
	ErrExists  = errors.New("already exists (overwrite not allowed)")
	ErrChanged = errors.New("file changed while being read")
	ErrInvalid = errors.New("invalid request")
)

var codes = []struct {
	code string
	err  error
}{
	{"denied", ErrDenied}, {"not_found", ErrNotFound}, {"exists", ErrExists},
	{"expired", grants.ErrExpired}, {"revoked", grants.ErrRevoked},
	{"changed", ErrChanged}, {"invalid", ErrInvalid},
}

func toWire(err error) errMsg {
	for _, c := range codes {
		if errors.Is(err, c.err) {
			return errMsg{Code: c.code}
		}
	}
	return errMsg{Code: "failed", Message: err.Error()}
}

func fromWire(m errMsg) error {
	for _, c := range codes {
		if c.code == m.Code {
			return c.err
		}
	}
	return fmt.Errorf("remote: %s", m.Message)
}
