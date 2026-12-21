package remotefs

import (
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/chunkcodec"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/merkle"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// Chunks cuts r into content-defined chunks with p, so two devices using the
// same parameters cut identical chunks from identical content.
func Chunks(r io.Reader, p chunk.Params) ([]manifest.Chunk, error) {
	c, err := chunk.New(r, p)
	if err != nil {
		return nil, err
	}
	out := []manifest.Chunk{}
	for {
		b, err := c.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, manifest.Chunk{Hash: merkle.HashChunk(b), Size: len(b)})
	}
}

// ContentID names content by its chunk hashes (the Merkle root).
func ContentID(cs []manifest.Chunk) string {
	hs := make([][]byte, len(cs))
	for i, c := range cs {
		hs[i] = c.Hash
	}
	r := merkle.Root(hs)
	if r == nil {
		return "empty"
	}
	return hex.EncodeToString(r[:16])
}

func offsets(cs []manifest.Chunk) []int64 {
	o := make([]int64, len(cs))
	var n int64
	for i, c := range cs {
		o[i] = n
		n += int64(c.Size)
	}
	return o
}

// missing lists the chunks part doesn't hold yet. A chunk counts as held
// when its bytes at its offset hash right, so an interrupted write resumes
// where it stopped. local (optional) supplies chunks this device already
// has elsewhere (a moved or copied file); they're written in place here.
func missing(part *os.File, cs []manifest.Chunk, local func([]byte) []byte) ([]int, error) {
	offs := offsets(cs)
	var need []int
	for i, c := range cs {
		b := make([]byte, c.Size)
		if n, _ := part.ReadAt(b, offs[i]); n == c.Size && string(merkle.HashChunk(b)) == string(c.Hash) {
			continue
		}
		if local != nil {
			if lb := local(c.Hash); lb != nil && len(lb) == c.Size && string(merkle.HashChunk(lb)) == string(c.Hash) {
				if _, err := part.WriteAt(lb, offs[i]); err != nil {
					return nil, err
				}
				continue
			}
		}
		need = append(need, i)
	}
	return need, nil
}

// stream is one side of a connection: frames, and chunk sealing with a
// counter per direction (the AAD index), so chunks can't be replayed or
// reordered.
type stream struct {
	w          *wire.Conn
	codec      *chunkcodec.Codec
	send, recv *secure.ContentKey // nil outside e2e
	sent, got  uint64
	moved      int64 // chunk bytes sent and received
}

func newStream(conn io.ReadWriteCloser, mode secure.Mode, pairKey, sid []byte, initiator bool) (*stream, error) {
	codec, err := chunkcodec.New(chunk.Default.Max)
	if err != nil {
		return nil, err
	}
	s := &stream{w: wire.New(conn), codec: codec}
	if mode == secure.ModeE2E {
		i, r, err := secure.StreamKeys(pairKey, sid, "fs/v1")
		if err != nil {
			return nil, err
		}
		s.send, s.recv = i, r
		if !initiator {
			s.send, s.recv = r, i
		}
	}
	return s, nil
}

func (s *stream) sendChunk(raw []byte) error {
	s.moved += int64(len(raw))
	flags, p := s.codec.Seal(raw, false, s.send, s.sent)
	err := s.w.SendChunk(wire.Chunk{Index: s.sent, Flags: flags, Payload: p})
	s.sent++
	return err
}

// recvChunk reads the next chunk frame and checks it against c. A control
// frame instead is the other side's error.
func (s *stream) recvChunk(c manifest.Chunk) ([]byte, error) {
	f, err := s.w.Recv()
	if err != nil {
		return nil, err
	}
	if f.Chunk == nil {
		return nil, s.unexpected(f)
	}
	if f.Chunk.Index != s.got {
		return nil, fmt.Errorf("remote: chunk %d out of order", f.Chunk.Index)
	}
	s.got++
	s.moved += int64(c.Size)
	return s.codec.Open(f.Chunk.Payload, f.Chunk.Flags, s.recv, f.Chunk.Index, c.Size, c.Hash)
}

func (s *stream) fail(err error) error { return s.w.Send("error", toWire(err)) }

// expect reads a control frame of kind into v (nil to skip its body).
func (s *stream) expect(kind string, v any) error {
	f, err := s.w.Recv()
	if err != nil {
		return err
	}
	if f.Kind != kind {
		return s.unexpected(f)
	}
	if v == nil {
		return nil
	}
	return f.Decode(v)
}

func (s *stream) unexpected(f wire.Frame) error {
	if f.Kind == "error" {
		var m errMsg
		f.Decode(&m)
		return fromWire(m)
	}
	return fmt.Errorf("remote: unexpected %q", f.Kind)
}

// receiveInto asks for the chunks part lacks and writes them at their
// offsets. It returns after the last one.
func (s *stream) receiveInto(part *os.File, cs []manifest.Chunk, local func([]byte) []byte) error {
	need, err := missing(part, cs, local)
	if err != nil {
		return err
	}
	if err := s.w.Send("need", needMsg{Idx: need}); err != nil {
		return err
	}
	offs := offsets(cs)
	for _, i := range need {
		b, err := s.recvChunk(cs[i])
		if err != nil {
			return err
		}
		if _, err := part.WriteAt(b, offs[i]); err != nil {
			return err
		}
	}
	var size int64
	for _, c := range cs {
		size += int64(c.Size)
	}
	if err := part.Truncate(size); err != nil {
		return err
	}
	return part.Sync()
}

// sendFrom sends the chunks asked for, re-checking each against its hash:
// a file that changed since it was cut is ErrChanged.
func (s *stream) sendFrom(f io.ReaderAt, cs []manifest.Chunk, need []int) error {
	offs := offsets(cs)
	for _, i := range need {
		if i < 0 || i >= len(cs) {
			return ErrInvalid
		}
		b := make([]byte, cs[i].Size)
		if _, err := f.ReadAt(b, offs[i]); err != nil || string(merkle.HashChunk(b)) != string(cs[i].Hash) {
			return ErrChanged
		}
		if err := s.sendChunk(b); err != nil {
			return err
		}
	}
	return nil
}
