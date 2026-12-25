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
	"github.com/AnoRebel/halyard/core/pkg/zipview"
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
	// Have is how much of that is there already: progress goes on from it.
	Have int64 `json:"have,omitempty"`
}

type partialMsg struct {
	Left int `json:"left"` // files not taken
}

type needMsg struct {
	Need []byte `json:"need"`
	// Size replaces the one in accept, once files were chosen after it.
	Size *int64 `json:"size,omitempty"`
	Have int64  `json:"have,omitempty"` // as in accept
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
	resize := func(n *int64) {
		if n != nil && *n >= 0 && *n <= m.TotalSize {
			ev.TotalBytes = *n
		}
	}
	resize(acc.Size)
	has := func(n int64) {
		if n <= ev.TotalBytes {
			ev.Bytes = max(ev.Bytes, n)
		}
	}
	has(acc.Have)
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
		ev.TotalBytes = max(ev.TotalBytes, ev.Bytes)
		emit(events.Progress, nil)
	}}
	ctx, cancel := context.WithCancel(ctx)
	defer ls.close()
	defer cancel()
	lanes := min(acc.Lanes, off.Lanes)
	for round := 1; ; round++ {
		if lanes > 0 && sizeOf(m, need) >= laneMinBytes {
			ls.open(ctx, lanes, l.Lane)
			lanes = 0
		}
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
			evMu.Lock()
			resize(n.Size)
			has(n.Have)
			evMu.Unlock()
		case "decline": // after a look into a ZIP file
			emit(events.Declined, nil)
			return ErrDeclined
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

func sizeOf(m *manifest.Manifest, chunks []byte) (n int64) {
	for i, ch := range m.Chunks {
		if bit(chunks, i) {
			n += int64(ch.Size)
		}
	}
	return n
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
	Unpacked  []string             // files taken out of ZIP files: their final paths
	Problems  []string             // what couldn't be taken out of them, and why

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
	// Choose, if set, is asked after Accept which files to receive, and may
	// still decline (false). in is nil for text.
	Choose func(m *manifest.Manifest, in Inside) (c Choice, ok bool)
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
		return nil, r.decline(ctx, c)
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
		if r.Choose != nil {
			if _, ok := r.Choose(m, nil); !ok {
				return nil, r.decline(ctx, c)
			}
		}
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

	in := &incoming{r: r, c: c, m: m, key: ck, offered: off, ev: &ev, emit: emit}
	defer in.close()
	var choice Choice
	if r.Choose != nil {
		var ok bool
		choice, ok = r.Choose(m, in)
		if err := in.Err(); err != nil {
			return nil, in.fail(err)
		}
		if !ok {
			err := r.decline(ctx, c)
			in.close()
			if s, lerr := journal.Load(r.State, m.SessionID); errors.Is(err, ErrDeclined) && lerr == nil && s.Undecided {
				err = errors.Join(err, journal.Discard(r.State, m.SessionID)) // written only to look inside
			}
			return nil, err
		}
	}
	return in.receive(ctx, choice, res)
}

func (r *Receiver) decline(ctx context.Context, c *wire.Conn) error {
	if err := ctx.Err(); err != nil {
		return err // stopped, not refused: the sender may come back
	}
	c.Send("decline", declineMsg{Reason: "declined"})
	return ErrDeclined
}

// incoming is one file session on one connection.
type incoming struct {
	r       *Receiver
	c       *wire.Conn
	m       *manifest.Manifest
	key     *secure.ContentKey
	offered offerMsg

	// Once something is asked for (open):
	j        *journal.Journal
	fresh    bool // nothing was accepted before
	closed   bool
	z        *zips
	lanes    *laneReceiver
	leave    func() // ends the lanes' registration
	accepted bool
	size     int64 // as last told the sender

	evMu sync.Mutex // lanes report progress, too
	ev   *events.Event
	emit func(string, error)
}

func (in *incoming) open() error {
	if in.j != nil {
		return nil
	}
	s, err := journal.Load(in.r.State, in.m.SessionID)
	in.fresh = err != nil || s.Undecided
	if in.j, err = resumeOrCreate(in.r.State, in.r.Dest, in.m); err != nil {
		return err
	}
	in.lanes = newLaneReceiver(in.store)
	in.z = newZips(in.j, in.fetch)
	in.size = in.m.TotalSize
	return nil
}

func (in *incoming) close() {
	if in.j == nil || in.closed {
		return
	}
	in.closed = true
	if in.leave != nil {
		in.leave()
		in.leave = nil
	}
	in.lanes.stop(true) // before the journal closes
	in.j.Close()
}

func (in *incoming) fail(err error) error {
	if in.lanes != nil {
		in.lanes.stop(true)
		in.j.Checkpoint()
	}
	in.evMu.Lock()
	defer in.evMu.Unlock()
	kind := events.Failed
	if errors.Is(err, ErrInterrupted) {
		kind = events.Paused
	}
	in.emit(kind, err)
	return err
}

// List, CheckPassword and Err implement Inside.
func (in *incoming) List(file int) ([]zipview.Entry, error) {
	if err := in.open(); err != nil {
		return nil, err
	}
	if in.fresh {
		if err := in.j.SetUndecided(true); err != nil {
			return nil, err
		}
	}
	return in.z.List(file)
}

func (in *incoming) CheckPassword(c ZipChoice) error {
	if _, err := in.List(c.File); err != nil {
		return err
	}
	return in.z.CheckPassword(c)
}

func (in *incoming) Err() error {
	if in.z == nil {
		return nil
	}
	return in.z.Err()
}

func (in *incoming) store(ch *wire.Chunk) error {
	i := int(ch.Index)
	if i < 0 || i >= len(in.m.Chunks) {
		return fmt.Errorf("transfer: chunk index %d out of range", i)
	}
	raw, err := in.r.Codec.Open(ch.Payload, ch.Flags, in.key, ch.Index, in.m.Chunks[i].Size, in.m.Chunks[i].Hash)
	if err != nil {
		return nil // corrupt: stays missing and is asked for again
	}
	if err := in.j.WriteChunk(i, raw); err != nil {
		return err
	}
	every := in.r.CheckpointEvery
	if every <= 0 {
		every = 64
	}
	in.evMu.Lock()
	in.ev.Chunks++
	in.ev.Bytes += int64(len(raw))
	in.ev.TotalBytes = max(in.ev.TotalBytes, in.ev.Bytes) // a look into a ZIP file came on top
	durable := in.ev.Chunks%every == 0
	in.emit(events.Progress, nil)
	in.evMu.Unlock()
	if durable {
		return in.j.Checkpoint()
	}
	return nil
}

// ask requests chunks: the first time by accepting the offer. size is how
// much the receiver takes in all, if it is known and not everything, and have
// how much of it is there.
func (in *incoming) ask(need []byte, size *int64, have int64) error {
	if in.accepted {
		if err := in.c.Send("need", needMsg{Need: need, Size: size, Have: have}); err != nil {
			return interrupted(err)
		}
		return nil
	}
	acc := acceptMsg{Zstd: in.r.Zstd, Need: need, Size: size, Have: have}
	if in.r.Lanes != nil && in.offered.Lanes > 0 {
		acc.Lanes = min(in.offered.Lanes, MaxLanes)
		in.leave = in.r.Lanes(in.lanes.join)
	}
	if err := in.c.Send("accept", acc); err != nil {
		return interrupted(err)
	}
	in.accepted = true
	in.evMu.Lock()
	defer in.evMu.Unlock()
	in.emit(events.Started, nil)
	return nil
}

// round stores what arrives until the sender says that is all.
func (in *incoming) round() error {
	for {
		f, err := in.c.Recv()
		if err != nil {
			return interrupted(err)
		}
		if f.Chunk != nil {
			if err := in.store(f.Chunk); err != nil {
				return err
			}
			continue
		}
		var sent sentMsg
		if f.Kind != "sent" || f.Decode(&sent) != nil {
			return fmt.Errorf("transfer: unexpected %q", f.Kind)
		}
		if err := in.lanes.wait(sent); err != nil {
			return err
		}
		return in.j.Checkpoint()
	}
}

// fetch gets single chunks to look into a ZIP file.
func (in *incoming) fetch(chunks []int) error {
	for try := 0; ; try++ {
		bf, any := make([]byte, (len(in.m.Chunks)+7)/8), false
		for _, i := range chunks {
			if !in.j.Have(i) {
				bf[i/8] |= 1 << (i % 8)
				any = true
			}
		}
		if !any {
			return nil
		}
		if try == 3 {
			return errStalled
		}
		if err := in.ask(bf, nil, 0); err != nil {
			return err
		}
		if err := in.round(); err != nil {
			return err
		}
	}
}

// ErrInterrupted: the connection ended while files were being received. What
// arrived is kept, and the sender can go on where it stopped.
var ErrInterrupted = errors.New("the connection was lost before everything arrived")

func interrupted(err error) error { return fmt.Errorf("%w: %w", ErrInterrupted, err) }

var errStalled = errors.New("transfer: no progress after 3 rounds (chunks keep failing verification)")

// need is what is still missing, of one part if only that is wanted.
func (in *incoming) need() ([]byte, error) {
	if err := in.z.want(); err != nil {
		return nil, err
	}
	first, count := 0, len(in.m.Chunks)
	if p := in.r.Part; p >= 0 && p < len(in.m.Parts) {
		first, count = in.m.Parts[p].FirstChunk, in.m.Parts[p].ChunkCount
	}
	bf := make([]byte, (len(in.m.Chunks)+7)/8)
	for _, i := range in.j.Missing() {
		if i >= first && i < first+count {
			bf[i/8] |= 1 << (i % 8)
		}
	}
	return bf, nil
}

// resized returns the size of the chosen files when it changed.
func (in *incoming) resized(res *Result) *int64 {
	_, res.Size = in.j.Due()
	if in.j.Chosen() == nil || res.Size == in.size {
		return nil
	}
	in.size = res.Size
	in.evMu.Lock()
	defer in.evMu.Unlock()
	in.ev.TotalBytes = max(res.Size, in.ev.Bytes)
	return &res.Size
}

func (in *incoming) receive(ctx context.Context, choice Choice, res *Result) (*Result, error) {
	if err := in.open(); err != nil {
		return nil, err
	}
	if err := in.j.SetUndecided(false); err != nil {
		return nil, err
	}
	if len(choice.Names) > 0 {
		if err := in.j.Rename(choice.Names); err != nil {
			return nil, err
		}
	}
	if !choice.Empty() {
		zips := map[int][]int{}
		for _, z := range choice.Zips {
			zips[z.File], in.z.password[z.File] = z.Entries, z.Password
		}
		if err := in.j.Choose(choice.Files, zips); err != nil {
			return nil, err
		}
	}
	fail := func(err error) (*Result, error) { return nil, in.fail(err) }
	files, _ := in.j.Due()
	res.Files = append([]int{}, files...) // not nil: nil means it isn't known
	most, stalls := in.have(), 0
	for {
		bf, err := in.need()
		if err != nil {
			return fail(err)
		}
		size := in.resized(res)
		if !in.accepted || bytes.Count(bf, []byte{0}) != len(bf) {
			if err := in.ask(bf, size, in.there()); err != nil {
				return fail(err)
			}
			if err := in.round(); err != nil {
				return fail(err)
			}
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			if n := in.have(); n > most {
				most, stalls = n, 0
			} else if stalls++; stalls >= 3 {
				return fail(errStalled)
			}
			continue
		}
		if len(in.j.Missing()) > 0 { // only a part was requested
			in.emit(events.Paused, nil)
			return res, in.c.Send("complete", struct{}{})
		}
		in.lanes.stop(true)
		unpacked, err := in.z.unpack(in.r.Collision)
		if err != nil {
			return fail(err)
		}
		res.Unpacked, res.Problems = append(res.Unpacked, unpacked...), in.z.problems
		paths, err := in.j.Finalize(in.r.Collision)
		if errors.Is(err, journal.ErrIncomplete) { // corrupt on disk: refetch
			in.lanes.stop(false)
			continue
		}
		if err != nil {
			return fail(err)
		}
		res.Paths = paths
		return res, in.end(res)
	}
}

// there is how many of the bytes to receive arrived already, also before this
// connection. This side's progress goes on from it, too.
func (in *incoming) there() int64 {
	_, n := in.j.Due()
	for _, i := range in.j.Missing() {
		n -= int64(in.m.Chunks[i].Size)
	}
	n = max(n, 0)
	in.evMu.Lock()
	defer in.evMu.Unlock()
	in.ev.Bytes = max(in.ev.Bytes, n)
	return n
}

func (in *incoming) have() (n int) {
	for i := range in.m.Chunks {
		if in.j.Have(i) {
			n++
		}
	}
	return n
}

// end tells the sender how it ended.
func (in *incoming) end(res *Result) error {
	res.Left = in.j.Left()
	if len(res.Left) == 0 {
		res.Complete = true
		in.emit(events.Completed, nil)
		return in.c.Send("complete", struct{}{})
	}
	if res.Kept = in.r.KeepRest && in.offered.Partial; !res.Kept {
		if err := in.j.Discard(); err != nil {
			return in.fail(err)
		}
	}
	in.emit(events.Partial, nil)
	if in.offered.Partial {
		return in.c.Send("partial", partialMsg{Left: len(res.Left)})
	}
	return in.c.Send("complete", struct{}{})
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
