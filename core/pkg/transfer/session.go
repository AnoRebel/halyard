package transfer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/chunkcodec"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/merkle"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

// Protocol (after the secure handshake, over wire frames):
//
//	S→R offer    {manifest, sig, key?, zstd}   sig = Ed25519(sender, manifestSigCtx||manifest)
//	R→S accept   {zstd, need}  | decline {reason}
//	S→R chunk frames for every bit set in need, then "sent"
//	R→S need     {need}        (what is still missing, incl. corrupt chunks)
//	… repeat …
//	R→S complete | partial {left}   partial: files were left out, which only
//	                                a sender whose offer says partial is told
//
// need is a bitfield (bit i = chunk i), so a receiver asks only for missing
// chunks, or only for one part's chunks. Chunks may also arrive on extra
// connections (see lanes.go).

// heldAfter is how long a recipient may take to answer an offer before the
// sender reports that it waits (events.Held).
const heldAfter = 2 * time.Second

const manifestSigCtx = "halyard/manifest/v1|"

type offerMsg struct {
	Manifest json.RawMessage `json:"manifest"`
	Sig      []byte          `json:"sig"`
	Key      []byte          `json:"key,omitempty"` // content key wrapped for this peer (e2e)
	Zstd     bool            `json:"zstd"`
	Lanes    int             `json:"lanes,omitempty"` // extra connections the sender can open
	// Partial: the receiver may end with "partial" and ask for more later.
	Partial bool `json:"partial,omitempty"`
}

type acceptMsg struct {
	Zstd bool   `json:"zstd"`
	Need []byte `json:"need"`
	// Lanes is how many extra connections the receiver takes.
	Lanes int `json:"lanes,omitempty"`
	// Size is how many bytes the receiver takes when it chose only some of
	// the files.
	Size *int64 `json:"size,omitempty"`
}

type partialMsg struct {
	Left int `json:"left"` // files not taken
}

type needMsg struct {
	Need []byte `json:"need"`
}

type declineMsg struct {
	Reason string `json:"reason"`
}

var (
	ErrDeclined = errors.New("transfer: recipient declined")
	// ErrPartial is how Serve ends when the recipient took only some files:
	// it may ask for the others later.
	ErrPartial       = errors.New("transfer: the recipient took only some of the files")
	ErrBadOffer      = errors.New("transfer: invalid offer")
	ErrSourceChanged = errors.New("transfer: source file changed since the session was prepared")
)

// SignManifest returns the sender's signature over the encoded manifest.
func SignManifest(sign func([]byte) []byte, encoded []byte) []byte {
	return sign(append([]byte(manifestSigCtx), encoded...))
}

// Sender serves one prepared session. It is safe to Serve several
// recipients concurrently.
type Sender struct {
	Manifest *manifest.Manifest
	Encoded  []byte // manifest.Encode(Manifest)
	Sig      []byte // SignManifest over Encoded (by the original sender)
	Sources  Sources
	Key      *secure.ContentKey // nil unless e2e
	Codec    *chunkcodec.Codec
	Events   *events.Bus
	// Seed, when set, makes this a seeding recipient: chunks come from its
	// journal.
	Seed *journal.Journal
	// Open opens content:// sources (Options.Open).
	Open Opener

	once    sync.Once
	offsets []int64
	fileOf  []int
}

func (s *Sender) index() {
	s.once.Do(func() {
		m := s.Manifest
		s.offsets, s.fileOf = make([]int64, len(m.Chunks)), make([]int, len(m.Chunks))
		for fi, f := range m.Files {
			var off int64
			for c := f.FirstChunk; c < f.FirstChunk+f.ChunkCount; c++ {
				s.fileOf[c], s.offsets[c] = fi, off
				off += int64(m.Chunks[c].Size)
			}
		}
	})
}

func (s *Sender) readChunk(i int) ([]byte, error) {
	if s.Seed != nil {
		return s.Seed.ReadChunk(i)
	}
	s.index()
	p, ok := s.Sources[s.fileOf[i]]
	if !ok {
		return nil, fmt.Errorf("transfer: no source for chunk %d", i)
	}
	f, err := s.Open.open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, s.Manifest.Chunks[i].Size)
	if _, err := f.ReadAt(b, s.offsets[i]); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrSourceChanged, p, err)
	}
	if !bytes.Equal(merkle.HashChunk(b), s.Manifest.Chunks[i].Hash) {
		return nil, fmt.Errorf("%w: %s", ErrSourceChanged, p)
	}
	return b, nil
}

// Serve runs the session with one connected, authenticated recipient.
func (s *Sender) Serve(ctx context.Context, l Link) error {
	m, c, peer := s.Manifest, l.Conn, l.Peer
	if !isRecipient(m, peer.Key) {
		return fmt.Errorf("transfer: peer %s is not a recipient", peer.ID)
	}
	if err := secure.Mode(m.Mode).CheckPath(l.Relay); err != nil {
		return err
	}
	off := offerMsg{Manifest: s.Encoded, Sig: s.Sig, Zstd: m.Compression}
	if s.Key != nil {
		w, err := s.Key.Wrap(peer.PairKey)
		if err != nil {
			return err
		}
		off.Key = w
	}
	if l.Lane != nil && m.Text == nil {
		off.Lanes = MaxLanes
	}
	off.Partial = m.Text == nil
	ev := events.Event{Session: m.SessionID, Direction: "send", Peer: peer.ID, Path: l.Path,
		TotalBytes: m.TotalSize, Recipients: len(m.Recipients)}
	emit := func(kind string, err error) {
		e := ev
		e.Kind = kind
		if err != nil {
			e.Error = err.Error()
		}
		s.Events.Emit(e)
	}
	fail := func(err error) error { emit(events.Failed, err); return err }

	if err := c.Send("offer", off); err != nil {
		return fail(err)
	}
	var hm sync.Mutex
	answered := false
	t := time.AfterFunc(heldAfter, func() {
		hm.Lock()
		defer hm.Unlock()
		if !answered {
			emit(events.Held, nil)
		}
	})
	f, err := c.Recv()
	t.Stop()
	hm.Lock()
	answered = true
	hm.Unlock()
	if err != nil {
		return fail(err)
	}
	var acc acceptMsg
	switch f.Kind {
	case "decline":
		emit(events.Declined, nil)
		return ErrDeclined
	case "accept":
		if err := f.Decode(&acc); err != nil {
			return fail(err)
		}
	default:
		return fail(fmt.Errorf("transfer: unexpected %q", f.Kind))
	}
	if acc.Size != nil && *acc.Size >= 0 && *acc.Size < m.TotalSize {
		ev.TotalBytes = *acc.Size
	}
	emit(events.Started, nil)
	compress := off.Zstd && acc.Zstd
	need := acc.Need
	var evMu sync.Mutex
	counted := make([]byte, (len(m.Chunks)+7)/8)
	ls := &laneSender{s: s, compress: compress, lanes: map[int]*wire.Conn{}, progress: func(i int) {
		evMu.Lock()
		defer evMu.Unlock()
		if bit(counted, i) {
			return // sent again: progress must not pass the total
		}
		counted[i/8] |= 1 << (i % 8)
		ev.Chunks++
		ev.Bytes += int64(m.Chunks[i].Size)
		emit(events.Progress, nil)
	}}
	ctx, cancel := context.WithCancel(ctx)
	defer ls.close()
	defer cancel()
	if n := min(acc.Lanes, off.Lanes); n > 0 {
		var left int64
		for i, ch := range m.Chunks {
			if bit(need, i) {
				left += int64(ch.Size)
			}
		}
		if left >= laneMinBytes {
			ls.open(ctx, n, l.Lane)
		}
	}
	for round := 1; ; round++ {
		if err := ls.round(ctx, round, need, c); err != nil {
			cancel()
			evMu.Lock() // lanes may still be reporting progress
			defer evMu.Unlock()
			return fail(err)
		}
		f, err := c.Recv()
		if err != nil {
			return fail(err)
		}
		switch f.Kind {
		case "complete":
			emit(events.Completed, nil)
			return nil
		case "partial":
			if !off.Partial {
				return fail(errors.New(`transfer: unexpected "partial"`))
			}
			emit(events.Partial, nil)
			return ErrPartial
		case "need":
			var n needMsg
			if err := f.Decode(&n); err != nil {
				return fail(err)
			}
			need = n.Need
		default:
			return fail(fmt.Errorf("transfer: unexpected %q", f.Kind))
		}
	}
}

func isRecipient(m *manifest.Manifest, key []byte) bool {
	for _, r := range m.Recipients {
		if bytes.Equal(r.Key, key) {
			return true
		}
	}
	return false
}

func bit(bf []byte, i int) bool { return i/8 < len(bf) && bf[i/8]&(1<<(i%8)) != 0 }

// Result is what a receiver ends up with.
type Result struct {
	SessionID string
	Paths     []string             // final paths, relative to the destination
	Text      *manifest.InlineText // inline text payloads
	Complete  bool                 // false when only a part was requested
	Files     []int                // files taken in this run (indexes in the manifest)
	Size      int64                // their size
	Left      []int                // files left out
	Kept      bool                 // the ones left out can be asked for later

	// What a seeding recipient needs to serve this session to others
	// (in memory only; the content key is never written to disk).
	Manifest *manifest.Manifest
	Encoded  []byte
	Sig      []byte
	Key      *secure.ContentKey
}

// Receiver accepts sessions into a destination directory.
type Receiver struct {
	State     string // engine state dir (journals)
	Dest      string
	Codec     *chunkcodec.Codec
	Events    *events.Bus
	Collision journal.Collision
	Zstd      bool // this device can decompress zstd
	// Part limits the transfer to one part (index into Manifest.Parts);
	// -1 or no parts means everything.
	Part int
	// Accept is asked before anything is written; nil accepts.
	Accept func(*manifest.Manifest) bool
	// Choose, if set, is asked after Accept which files to receive, as
	// indexes in the manifest. nil keeps an earlier choice, or takes all.
	Choose func(*manifest.Manifest) []int
	// KeepRest remembers a transfer some files were left out of, so that a
	// sender that keeps it, too, can deliver more of them later.
	KeepRest bool
	// CheckpointEvery makes progress durable every N chunks (default 64).
	CheckpointEvery int
	Path            string
	// Mode is the encryption mode negotiated for this connection; a manifest
	// with a different mode is rejected before anything is written.
	Mode secure.Mode
	// Relay is true when the connection runs through a relay (e2e only).
	Relay bool
	// Lanes, if set, makes join reachable for the session's extra
	// connections until leave is called. join returns when the lane ends.
	Lanes func(join func(*wire.Conn)) (leave func())
}

// Receive runs one session with an authenticated peer: the sender, or (when
// the manifest allows seeding) another recipient. An interrupted session is
// resumed from its journal on the next Receive for the same session.
func (r *Receiver) Receive(ctx context.Context, c *wire.Conn, peer secure.Peer) (*Result, error) {
	f, err := c.Recv()
	if err != nil {
		return nil, err
	}
	var off offerMsg
	if f.Kind != "offer" || f.Decode(&off) != nil {
		return nil, ErrBadOffer
	}
	m, err := manifest.Decode(off.Manifest)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadOffer, err)
	}
	if len(m.Sender.Key) != ed25519.PublicKeySize ||
		!ed25519.Verify(m.Sender.Key, append([]byte(manifestSigCtx), off.Manifest...), off.Sig) {
		return nil, fmt.Errorf("%w: manifest signature", ErrBadOffer)
	}
	if r.Mode != "" {
		if err := secure.CheckMatch(r.Mode, secure.Mode(m.Mode)); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadOffer, err)
		}
	}
	if err := secure.Mode(m.Mode).CheckPath(r.Relay); err != nil {
		return nil, err
	}
	fromSender := bytes.Equal(peer.Key, m.Sender.Key)
	if !fromSender && !(m.Seeding && isRecipient(m, peer.Key)) {
		return nil, fmt.Errorf("%w: peer %s may not serve this session", ErrBadOffer, peer.ID)
	}
	var ck *secure.ContentKey
	if m.Mode == string(secure.ModeE2E) {
		if ck, err = secure.Unwrap(peer.PairKey, []byte(m.SessionID), off.Key); err != nil {
			return nil, fmt.Errorf("%w: content key", ErrBadOffer)
		}
	}
	if r.Accept != nil && !r.Accept(m) {
		if err := ctx.Err(); err != nil {
			return nil, err // stopped, not refused: the sender may come back
		}
		c.Send("decline", declineMsg{Reason: "declined"})
		return nil, ErrDeclined
	}
	res := &Result{SessionID: m.SessionID, Manifest: m, Encoded: off.Manifest, Sig: off.Sig, Key: ck}
	ev := events.Event{Session: m.SessionID, Direction: "receive", Peer: peer.ID, Path: r.Path, TotalBytes: m.TotalSize}
	emit := func(kind string, err error) {
		e := ev
		e.Kind = kind
		if err != nil {
			e.Error = err.Error()
		}
		r.Events.Emit(e)
	}
	if m.Text != nil {
		if err := c.Send("accept", acceptMsg{}); err != nil {
			return nil, err
		}
		emit(events.Started, nil)
		if f, err := c.Recv(); err != nil || f.Kind != "sent" {
			return nil, fmt.Errorf("transfer: text session: %v", err)
		}
		res.Text, res.Complete = m.Text, true
		emit(events.Completed, nil)
		return res, c.Send("complete", struct{}{})
	}

	j, err := resumeOrCreate(r.State, r.Dest, m)
	if err != nil {
		return nil, err
	}
	defer j.Close()
	if r.Choose != nil {
		if files := r.Choose(m); files != nil {
			if err := j.Choose(files); err != nil {
				return nil, err
			}
		}
	}
	first, count := 0, len(m.Chunks)
	if r.Part >= 0 && r.Part < len(m.Parts) {
		first, count = m.Parts[r.Part].FirstChunk, m.Parts[r.Part].ChunkCount
	}
	need := func() []byte {
		bf := make([]byte, (len(m.Chunks)+7)/8)
		for _, i := range j.Missing() {
			if i >= first && i < first+count {
				bf[i/8] |= 1 << (i % 8)
			}
		}
		return bf
	}
	empty := func(bf []byte) bool { return bytes.Count(bf, []byte{0}) == len(bf) }
	var lanes *laneReceiver
	fail := func(err error) (*Result, error) {
		if lanes != nil {
			lanes.stop(true)
		}
		j.Checkpoint()
		emit(events.Failed, err)
		return nil, err
	}

	every := r.CheckpointEvery
	if every <= 0 {
		every = 64
	}
	var evMu sync.Mutex
	store := func(ch *wire.Chunk) error {
		i := int(ch.Index)
		if i < 0 || i >= len(m.Chunks) {
			return fmt.Errorf("transfer: chunk index %d out of range", i)
		}
		raw, err := r.Codec.Open(ch.Payload, ch.Flags, ck, ch.Index, m.Chunks[i].Size, m.Chunks[i].Hash)
		if err != nil {
			return nil // corrupt: stays missing and is asked for again
		}
		if err := j.WriteChunk(i, raw); err != nil {
			return err
		}
		evMu.Lock()
		ev.Chunks++
		ev.Bytes += int64(len(raw))
		durable := ev.Chunks%every == 0
		emit(events.Progress, nil)
		evMu.Unlock()
		if durable {
			return j.Checkpoint()
		}
		return nil
	}
	lanes = newLaneReceiver(store)
	defer lanes.stop(true) // before the journal closes
	acc := acceptMsg{Zstd: r.Zstd, Need: need()}
	res.Files, res.Size = j.Due()
	if j.Chosen() != nil {
		acc.Size, ev.TotalBytes = &res.Size, res.Size
	}
	if r.Lanes != nil && off.Lanes > 0 {
		acc.Lanes = min(off.Lanes, MaxLanes)
		defer r.Lanes(lanes.join)()
	}
	if err := c.Send("accept", acc); err != nil {
		return fail(err)
	}
	evMu.Lock()
	emit(events.Started, nil)
	evMu.Unlock()
	lastMissing, stalls := len(j.Missing())+1, 0
	for {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		f, err := c.Recv()
		if err != nil {
			return fail(err)
		}
		if f.Chunk != nil {
			if err := store(f.Chunk); err != nil {
				return fail(err)
			}
			continue
		}
		var sent sentMsg
		if f.Kind != "sent" || f.Decode(&sent) != nil {
			return fail(fmt.Errorf("transfer: unexpected %q", f.Kind))
		}
		if err := lanes.wait(sent); err != nil {
			return fail(err)
		}
		if err := j.Checkpoint(); err != nil {
			return fail(err)
		}
		if miss := len(j.Missing()); miss < lastMissing {
			lastMissing, stalls = miss, 0
		} else if stalls++; stalls >= 3 {
			return fail(errors.New("transfer: no progress after 3 rounds (chunks keep failing verification)"))
		}
		if bf := need(); !empty(bf) {
			if err := c.Send("need", needMsg{Need: bf}); err != nil {
				return fail(err)
			}
			continue
		}
		if len(j.Missing()) > 0 { // only a part was requested
			emit(events.Paused, nil)
			return res, c.Send("complete", struct{}{})
		}
		lanes.stop(true)
		paths, err := j.Finalize(r.Collision)
		if errors.Is(err, journal.ErrIncomplete) { // corrupt on disk: refetch
			lanes.stop(false)
			if err := c.Send("need", needMsg{Need: need()}); err != nil {
				return fail(err)
			}
			continue
		}
		if err != nil {
			return fail(err)
		}
		res.Paths = paths
		if left := j.Left(); len(left) > 0 {
			res.Left, res.Kept = left, r.KeepRest && off.Partial
			if !res.Kept {
				if err := j.Discard(); err != nil {
					return fail(err)
				}
			}
			emit(events.Partial, nil)
			if off.Partial {
				return res, c.Send("partial", partialMsg{Left: len(left)})
			}
			return res, c.Send("complete", struct{}{})
		}
		res.Complete = true
		emit(events.Completed, nil)
		return res, c.Send("complete", struct{}{})
	}
}

// resumeOrCreate reopens the journal of m's session when it holds exactly
// m and receives into dest. A journal for anything else (the sender
// changed the session, or the destination changed) is discarded: the
// receive starts afresh rather than finish another layout. One that holds a
// choice of files stays in its folder, where those files are.
func resumeOrCreate(state, dest string, m *manifest.Manifest) (*journal.Journal, error) {
	j, err := journal.Open(state, m.SessionID)
	if errors.Is(err, os.ErrNotExist) {
		return journal.Create(state, dest, m)
	}
	if err != nil {
		return nil, err
	}
	old, err1 := manifest.Encode(j.Manifest())
	cur, err2 := manifest.Encode(m)
	abs, err3 := filepath.Abs(dest)
	if err1 == nil && err2 == nil && err3 == nil && bytes.Equal(old, cur) && (j.Dest() == abs || j.Chosen() != nil) {
		return j, nil
	}
	if err := j.Discard(); err != nil {
		return nil, err
	}
	return journal.Create(state, dest, m)
}
