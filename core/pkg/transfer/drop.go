package transfer

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/secure"
)

// A drop is a whole e2e session in one file, for store-and-forward through
// a server. Format v1 (integers big-endian):
//
//	"HLYDROP1"
//	frame(header JSON) frame(manifest) frame(manifest signature)
//	then one frame per chunk, in index order: 4-byte flags || sealed chunk
//
// where frame = 4-byte length || bytes. The header is {"v":1} for a link
// drop (the content key travels in the link) or
// {"v":1,"seal":{"eph":…,"key":…}} for a drop sealed to one device.
const dropMagic = "HLYDROP1"

type dropHeader struct {
	V    int       `json:"v"`
	Seal *dropSeal `json:"seal,omitempty"`
}

type dropSeal struct {
	Eph []byte `json:"eph"`
	Key []byte `json:"key"`
}

// ErrBadDrop is returned for a drop that is malformed, not for us, or damaged.
var ErrBadDrop = errors.New("transfer: invalid drop")

func writeFrame(w io.Writer, b []byte) error {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(b)))
	if _, err := w.Write(n[:]); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

func readFrame(r io.Reader, limit int) ([]byte, error) {
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, err
	}
	if l := binary.BigEndian.Uint32(n[:]); int64(l) > int64(limit) {
		return nil, fmt.Errorf("%w: frame of %d bytes", ErrBadDrop, l)
	} else {
		b := make([]byte, l)
		_, err := io.ReadFull(r, b)
		return b, err
	}
}

// WriteDrop writes the session as a drop. to is the recipient device's key
// for a sealed drop, or nil for a link drop (share s.Key.Bytes() in the
// link). The manifest must have Drop set.
func (s *Sender) WriteDrop(w io.Writer, to ed25519.PublicKey) error {
	m := s.Manifest
	if !m.Drop || s.Key == nil {
		return errors.New("transfer: not an e2e drop manifest")
	}
	h := dropHeader{V: 1}
	if to != nil {
		eph, key, err := s.Key.SealToDevice(to)
		if err != nil {
			return err
		}
		h.Seal = &dropSeal{Eph: eph, Key: key}
	}
	hb, _ := json.Marshal(h)
	bw := bufio.NewWriter(w)
	bw.WriteString(dropMagic)
	for _, b := range [][]byte{hb, s.Encoded, s.Sig} {
		if err := writeFrame(bw, b); err != nil {
			return err
		}
	}
	for i := range m.Chunks {
		raw, err := s.readChunk(i)
		if err != nil {
			return err
		}
		flags, payload := s.Codec.Seal(raw, m.Compression, s.Key, uint64(i))
		var f [4]byte
		binary.BigEndian.PutUint32(f[:], flags)
		if err := writeFrame(bw, append(f[:], payload...)); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// ReceiveDrop unpacks a drop into r.Dest. Link drops need linkKey; sealed
// drops need self, which must be the drop's recipient.
func (r *Receiver) ReceiveDrop(ctx context.Context, rd io.Reader, linkKey []byte, self *identity.Identity) (*Result, error) {
	br := bufio.NewReader(rd)
	magic := make([]byte, len(dropMagic))
	if _, err := io.ReadFull(br, magic); err != nil || string(magic) != dropMagic {
		return nil, fmt.Errorf("%w: not a Halyard drop", ErrBadDrop)
	}
	var parts [3][]byte
	for i, limit := range []int{64 << 10, 256 << 20, ed25519.SignatureSize} {
		b, err := readFrame(br, limit)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadDrop, err)
		}
		parts[i] = b
	}
	var h dropHeader
	if err := json.Unmarshal(parts[0], &h); err != nil || h.V != 1 {
		return nil, fmt.Errorf("%w: header", ErrBadDrop)
	}
	m, err := manifest.Decode(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadDrop, err)
	}
	if len(m.Sender.Key) != ed25519.PublicKeySize ||
		!ed25519.Verify(m.Sender.Key, append([]byte(manifestSigCtx), parts[1]...), parts[2]) {
		return nil, fmt.Errorf("%w: manifest signature", ErrBadDrop)
	}
	if !m.Drop {
		return nil, fmt.Errorf("%w: manifest is not a drop", ErrBadDrop)
	}
	sid := []byte(m.SessionID)
	var ck *secure.ContentKey
	switch {
	case h.Seal != nil && self != nil:
		if !isRecipient(m, self.Public()) {
			return nil, fmt.Errorf("%w: sealed to another device", ErrBadDrop)
		}
		ck, err = secure.OpenFromDevice(*self, sid, h.Seal.Eph, h.Seal.Key)
	case h.Seal == nil && linkKey != nil:
		ck, err = secure.ContentKeyFromBytes(linkKey, sid)
	default:
		return nil, fmt.Errorf("%w: needs a link key (link drop) or this device's identity (sealed drop)", ErrBadDrop)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: key: %v", ErrBadDrop, err)
	}
	if r.Accept != nil && !r.Accept(m) {
		return nil, ErrDeclined
	}
	res := &Result{SessionID: m.SessionID, Manifest: m, Encoded: parts[1], Sig: parts[2], Key: ck}
	ev := events.Event{Session: m.SessionID, Direction: "receive", Peer: m.Sender.ID, Path: "drop", TotalBytes: m.TotalSize}
	emit := func(kind string, err error) {
		e := ev
		e.Kind = kind
		if err != nil {
			e.Error = err.Error()
		}
		r.Events.Emit(e)
	}
	emit(events.Started, nil)
	if m.Text != nil {
		res.Text, res.Complete = m.Text, true
		emit(events.Completed, nil)
		return res, nil
	}
	j, err := journal.Open(r.State, m.SessionID)
	if errors.Is(err, os.ErrNotExist) {
		j, err = journal.Create(r.State, r.Dest, m)
	} else if err == nil && !bytes.Equal(j.Manifest().MerkleRoot, m.MerkleRoot) {
		j.Close()
		return nil, fmt.Errorf("%w: differs from the journaled session", ErrBadDrop)
	}
	if err != nil {
		return nil, err
	}
	defer j.Close()
	fail := func(err error) (*Result, error) {
		j.Checkpoint()
		emit(events.Failed, err)
		return nil, err
	}
	biggest := 0
	for _, c := range m.Chunks {
		biggest = max(biggest, c.Size)
	}
	for i := range m.Chunks {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		b, err := readFrame(br, 4+biggest+64) // sealed ≤ raw + nonce + tag
		if err != nil || len(b) < 4 {
			return fail(fmt.Errorf("%w: chunk %d: %v", ErrBadDrop, i, err))
		}
		if j.Have(i) {
			continue
		}
		raw, err := r.Codec.Open(b[4:], binary.BigEndian.Uint32(b), ck, uint64(i), m.Chunks[i].Size, m.Chunks[i].Hash)
		if err != nil {
			return fail(fmt.Errorf("%w: chunk %d does not decrypt (wrong key or damaged drop)", ErrBadDrop, i))
		}
		if err := j.WriteChunk(i, raw); err != nil {
			return fail(err)
		}
		ev.Chunks++
		ev.Bytes += int64(len(raw))
		emit(events.Progress, nil)
	}
	paths, err := j.Finalize(r.Collision)
	if err != nil {
		return fail(err)
	}
	res.Paths, res.Complete = paths, true
	emit(events.Completed, nil)
	return res, nil
}
