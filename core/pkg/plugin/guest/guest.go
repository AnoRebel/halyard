//go:build wasip1

// Package guest is the Go SDK for writing Halyard plugins (ABI
// halyard.plugin/v1). Build with:
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin.wasm .
//
// Register handlers in init (a c-shared module never runs main):
//
//	func init() { guest.Handle("discover", discover) }
package guest

import (
	"encoding/json"
	"errors"
	"fmt"
	"unsafe"
)

// Handler handles one method; its result is sent back as JSON.
type Handler func(params json.RawMessage) (any, error)

var (
	handlers = map[string]Handler{}
	pinned   = map[uintptr][]byte{} // buffers the host is writing into
	last     []byte                 // the response the host is reading
)

// Handle registers h for method.
func Handle(method string, h Handler) { handlers[method] = h }

func init() {
	// The host asks which methods a plugin implements when it loads it.
	Handle("halyard.methods", func(json.RawMessage) (any, error) {
		ms := make([]string, 0, len(handlers))
		for m := range handlers {
			ms = append(ms, m)
		}
		return ms, nil
	})
}

//go:wasmexport halyard_abi
func abi() int32 { return 1 }

//go:wasmexport halyard_alloc
func alloc(size int32) int32 {
	b := make([]byte, size)
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	pinned[p] = b
	return int32(p)
}

//go:wasmexport halyard_call
func call(ptr, n int32) int64 {
	b := pinned[uintptr(ptr)][:n]
	delete(pinned, uintptr(ptr))
	last = respond(b)
	return int64(uintptr(unsafe.Pointer(unsafe.SliceData(last))))<<32 | int64(len(last))
}

func respond(b []byte) []byte {
	var req struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	var res any
	err := json.Unmarshal(b, &req)
	if err == nil {
		h, ok := handlers[req.Method]
		if !ok {
			err = fmt.Errorf("unknown method %q", req.Method)
		} else {
			res, err = h(req.Params)
		}
	}
	if err != nil {
		out, _ := json.Marshal(map[string]string{"error": err.Error()})
		return out
	}
	out, err := json.Marshal(map[string]any{"result": res})
	if err != nil {
		out, _ = json.Marshal(map[string]string{"error": err.Error()})
	}
	return out
}

//go:wasmimport halyard host_call
func hostCall(ptr unsafe.Pointer, n int32) int32

//go:wasmimport halyard host_result
func hostResult(ptr unsafe.Pointer)

// Host calls a host method (it must be allowed by the plugin's approved
// capabilities) and decodes its result into out, if not nil.
func Host(method string, params, out any) error {
	req, err := json.Marshal(map[string]any{"method": method, "params": params})
	if err != nil {
		return err
	}
	n := hostCall(unsafe.Pointer(unsafe.SliceData(req)), int32(len(req)))
	buf := make([]byte, n)
	if n > 0 {
		hostResult(unsafe.Pointer(unsafe.SliceData(buf)))
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal(buf, &r); err != nil {
		return err
	}
	if r.Error != "" {
		return errors.New(r.Error)
	}
	if out != nil && len(r.Result) > 0 {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}
