// Package wire frames the session protocol on a byte stream.
//
// Every frame is: type (1 byte) || length (4 bytes, big-endian) || body.
//   - type 0: control message, body is JSON {"t": "<kind>", ...}
//   - type 1: chunk, body is index (8) || flags (4) || payload
//
// The format is language-neutral so browser and mobile peers can speak it.
package wire

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

const (
	frameControl = 0
	frameChunk   = 1
	// MaxFrame bounds a frame body (largest chunk plus headroom).
	MaxFrame = 32 << 20
)

// ErrFrameTooLarge is returned for frames above MaxFrame.
var ErrFrameTooLarge = errors.New("wire: frame too large")

// Chunk is a chunk frame.
type Chunk struct {
	Index   uint64
	Flags   uint32
	Payload []byte
}

// Conn reads and writes frames. Writes are safe for concurrent use.
type Conn struct {
	r  *bufio.Reader
	wm sync.Mutex
	w  *bufio.Writer
	c  io.ReadWriteCloser
}

// New wraps a stream.
func New(c io.ReadWriteCloser) *Conn {
	return &Conn{r: bufio.NewReaderSize(c, 64<<10), w: bufio.NewWriterSize(c, 64<<10), c: c}
}

// Close closes the underlying stream.
func (c *Conn) Close() error { return c.c.Close() }

func (c *Conn) write(t byte, parts ...[]byte) error {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	if n > MaxFrame {
		return ErrFrameTooLarge
	}
	c.wm.Lock()
	defer c.wm.Unlock()
	var h [5]byte
	h[0] = t
	binary.BigEndian.PutUint32(h[1:], uint32(n))
	if _, err := c.w.Write(h[:]); err != nil {
		return err
	}
	for _, p := range parts {
		if _, err := c.w.Write(p); err != nil {
			return err
		}
	}
	return c.w.Flush()
}

// Send writes a control message. kind becomes the "t" field.
func (c *Conn) Send(kind string, msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	env, err := json.Marshal(struct {
		T string          `json:"t"`
		M json.RawMessage `json:"m"`
	}{kind, b})
	if err != nil {
		return err
	}
	return c.write(frameControl, env)
}

// SendChunk writes a chunk frame.
func (c *Conn) SendChunk(ch Chunk) error {
	var h [12]byte
	binary.BigEndian.PutUint64(h[:8], ch.Index)
	binary.BigEndian.PutUint32(h[8:], ch.Flags)
	return c.write(frameChunk, h[:], ch.Payload)
}

// Frame is one received frame: either Kind+Body (control) or Chunk.
type Frame struct {
	Kind  string
	Body  json.RawMessage
	Chunk *Chunk
}

// Decode unmarshals a control frame's body.
func (f Frame) Decode(v any) error { return json.Unmarshal(f.Body, v) }

// Recv reads the next frame.
func (c *Conn) Recv() (Frame, error) {
	var h [5]byte
	if _, err := io.ReadFull(c.r, h[:]); err != nil {
		return Frame{}, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > MaxFrame {
		return Frame{}, ErrFrameTooLarge
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c.r, body); err != nil {
		return Frame{}, err
	}
	switch h[0] {
	case frameControl:
		var env struct {
			T string          `json:"t"`
			M json.RawMessage `json:"m"`
		}
		if err := json.Unmarshal(body, &env); err != nil || env.T == "" {
			return Frame{}, fmt.Errorf("wire: bad control frame")
		}
		return Frame{Kind: env.T, Body: env.M}, nil
	case frameChunk:
		if n < 12 {
			return Frame{}, fmt.Errorf("wire: short chunk frame")
		}
		return Frame{Chunk: &Chunk{
			Index:   binary.BigEndian.Uint64(body[:8]),
			Flags:   binary.BigEndian.Uint32(body[8:12]),
			Payload: body[12:],
		}}, nil
	}
	return Frame{}, fmt.Errorf("wire: unknown frame type %d", h[0])
}
