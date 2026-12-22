package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/chunk"
	"github.com/AnoRebel/halyard/core/pkg/chunkcodec"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/identity"
	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/wire"
)

var small = chunk.Params{Polynomial: chunk.DefaultPolynomial, Min: 1 << 10, Avg: 4 << 10, Max: 16 << 10}

func ident(name string) identity.Identity {
	s := sha256.Sum256([]byte(name))
	return identity.FromSeed(s[:])
}

func party(i identity.Identity) manifest.Party {
	return manifest.Party{ID: i.ID(), Key: i.Public()}
}

func randBytes(n int, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func codec(t *testing.T) *chunkcodec.Codec {
	c, err := chunkcodec.New(small.Max)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// cutConn fails reads after limit bytes, simulating a dropped connection.
type cutConn struct {
	net.Conn
	left atomic.Int64
}

func (c *cutConn) Read(p []byte) (int, error) {
	if c.left.Load() <= 0 {
		c.Conn.Close()
		return 0, io.ErrUnexpectedEOF
	}
	if int64(len(p)) > c.left.Load() {
		p = p[:c.left.Load()]
	}
	n, err := c.Conn.Read(p)
	c.left.Add(-int64(n))
	return n, err
}

// connect runs the handshake over an in-memory pipe and returns both ends.
// cut > 0 drops the receiver's connection after that many bytes.
func connect(t *testing.T, server, client identity.Identity, sid string, cut int64) (sconn *wire.Conn, speer secure.Peer, rconn *wire.Conn, rpeer secure.Peer) {
	t.Helper()
	a, b := net.Pipe()
	var bc net.Conn = b
	var done sync.WaitGroup
	var serr error
	done.Go(func() { _, speer, serr = secure.Respond(a, server, nil) })
	rpeer, err := secure.Initiate(b, client, []byte(sid), server.Public())
	done.Wait()
	if err != nil || serr != nil {
		t.Fatal(err, serr)
	}
	if cut > 0 {
		cc := &cutConn{Conn: b}
		cc.left.Store(cut)
		bc = cc
	}
	return wire.New(a), speer, wire.New(bc), rpeer
}

type fixture struct {
	src        string
	sender     identity.Identity
	recipients []identity.Identity
	m          *manifest.Manifest
	s          *Sender
	sentChunks atomic.Int64
}

func newFixture(t *testing.T, mode string, nRecipients int, o Options, files map[string][]byte) *fixture {
	t.Helper()
	f := &fixture{src: t.TempDir(), sender: ident("sender")}
	root := filepath.Join(f.src, "payload")
	for name, data := range files {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i := range nRecipients {
		r := ident("r" + string(rune('a'+i)))
		f.recipients = append(f.recipients, r)
		o.Recipients = append(o.Recipients, party(r))
	}
	o.Sender, o.Mode, o.Params, o.Compression = party(f.sender), mode, small, true
	m, src, _, err := Prepare([]string{root}, o)
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := manifest.Encode(m)
	f.m = m
	f.s = &Sender{Manifest: m, Encoded: enc, Sig: SignManifest(f.sender.Sign, enc), Sources: src, Codec: codec(t), Events: &events.Bus{}}
	if mode == "e2e" {
		f.s.Key, _ = secure.NewContentKey([]byte(m.SessionID))
	}
	ch, _ := f.s.Events.Subscribe(1 << 16)
	go func() {
		for e := range ch {
			if e.Kind == events.Progress {
				f.sentChunks.Add(1)
			}
		}
	}()
	return f
}

func receiver(t *testing.T, state, dest string) *Receiver {
	return &Receiver{State: state, Dest: dest, Codec: codec(t), Zstd: true, Part: -1}
}

// run does one sender↔receiver exchange.
func (f *fixture) run(t *testing.T, r *Receiver, who identity.Identity, cut int64) (*Result, error, error) {
	sc, sp, rc, rp := connect(t, f.sender, who, f.m.SessionID, cut)
	var serr error
	var wg sync.WaitGroup
	wg.Go(func() { serr = f.s.Serve(context.Background(), Link{Conn: sc, Peer: sp}); sc.Close() })
	res, rerr := r.Receive(context.Background(), rc, rp)
	rc.Close()
	wg.Wait()
	return res, rerr, serr
}

func sameTree(t *testing.T, files map[string][]byte, dest string) {
	t.Helper()
	for name, data := range files {
		got, err := os.ReadFile(filepath.Join(dest, "payload", name))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%s differs: %v", name, err)
		}
	}
}

var payload = map[string][]byte{
	"big.bin":        randBytes(200_000, 1),
	"text/notes.txt": []byte(strings.Repeat("compressible line\n", 5000)),
	"text/empty.txt": {},
}

func TestSendReceiveAllModes(t *testing.T) {
	for _, mode := range []string{"e2e", "transport", "none"} {
		f := newFixture(t, mode, 1, Options{}, payload)
		dest := t.TempDir()
		res, rerr, serr := f.run(t, receiver(t, t.TempDir(), dest), f.recipients[0], 0)
		if rerr != nil || serr != nil || !res.Complete {
			t.Fatalf("%s: %v %v", mode, rerr, serr)
		}
		sameTree(t, payload, dest)
	}
}

func TestResumeFetchesOnlyMissing(t *testing.T) {
	f := newFixture(t, "e2e", 1, Options{}, payload)
	state, dest := t.TempDir(), t.TempDir()
	r := receiver(t, state, dest)
	r.CheckpointEvery = 1
	if _, err, _ := f.run(t, r, f.recipients[0], 60_000); err == nil {
		t.Fatal("expected the cut connection to fail")
	}
	ids, _ := journal.List(state)
	if len(ids) != 1 {
		t.Fatal("interrupted session not resumable")
	}
	// "Restart": new Receiver, same state dir.
	j, _ := journal.Open(state, ids[0])
	missing := len(j.Missing())
	j.Close()
	if missing == 0 || missing == len(f.m.Chunks) {
		t.Fatalf("cut should leave a partial session, missing=%d", missing)
	}
	f.sentChunks.Store(0)
	res, rerr, serr := f.run(t, receiver(t, state, dest), f.recipients[0], 0)
	if rerr != nil || serr != nil || !res.Complete {
		t.Fatal(rerr, serr)
	}
	if got := f.sentChunks.Load(); got != int64(missing) {
		t.Fatalf("resume sent %d chunks, want only the %d missing", got, missing)
	}
	sameTree(t, payload, dest)
}

func TestResumeOnlyTheSameSession(t *testing.T) {
	f := newFixture(t, "e2e", 1, Options{}, payload)
	state, dest := t.TempDir(), t.TempDir()
	// A journal for the same session ID and chunks but another layout,
	// then one for the same manifest but another destination: neither is
	// resumed.
	other := *f.m
	other.Files = append([]manifest.File(nil), f.m.Files...)
	for i := range other.Files {
		other.Files[i].Path = strings.Replace(other.Files[i].Path, "payload", "elsewhere", 1)
	}
	for _, stale := range []struct {
		m    *manifest.Manifest
		dest string
	}{{&other, dest}, {f.m, t.TempDir()}} {
		j, err := journal.Create(state, stale.dest, stale.m)
		if err != nil {
			t.Fatal(err)
		}
		j.Close()
		res, rerr, serr := f.run(t, receiver(t, state, dest), f.recipients[0], 0)
		if rerr != nil || serr != nil || !res.Complete {
			t.Fatal(rerr, serr)
		}
		sameTree(t, payload, dest)
		os.RemoveAll(filepath.Join(dest, "payload"))
	}
}

func TestCorruptChunkIsRequestedAgain(t *testing.T) {
	f := newFixture(t, "e2e", 1, Options{}, map[string][]byte{"a.bin": randBytes(20_000, 2)})
	sc, sp, rc, rp := connect(t, f.sender, f.recipients[0], f.m.SessionID, 0)
	go func() {
		wrapped, _ := f.s.Key.Wrap(sp.PairKey)
		sc.Send("offer", offerMsg{Manifest: f.s.Encoded, Sig: f.s.Sig, Key: wrapped})
		sc.Recv() // accept
		sc.SendChunk(wire.Chunk{Index: 0, Payload: []byte("garbage that fails authentication")})
		sc.Send("sent", struct{}{})
		fr, _ := sc.Recv()
		var n needMsg
		fr.Decode(&n)
		if fr.Kind != "need" || !bit(n.Need, 0) {
			t.Errorf("corrupt chunk 0 not requested again: %s", fr.Kind)
		}
		sc.Close()
	}()
	receiver(t, t.TempDir(), t.TempDir()).Receive(context.Background(), rc, rp)
}

func TestForgedManifestRejected(t *testing.T) {
	f := newFixture(t, "transport", 1, Options{}, map[string][]byte{"a": []byte("x")})
	f.s.Sig = SignManifest(ident("mallory").Sign, f.s.Encoded)
	if _, err, _ := f.run(t, receiver(t, t.TempDir(), t.TempDir()), f.recipients[0], 0); !errors.Is(err, ErrBadOffer) {
		t.Fatalf("forged manifest accepted: %v", err)
	}
}

func TestThreeRecipientsOneDrops(t *testing.T) {
	f := newFixture(t, "e2e", 3, Options{}, payload)
	var links []Link
	type rx struct {
		r    *Receiver
		conn *wire.Conn
		peer secure.Peer
		dest string
	}
	var rxs []rx
	for i, who := range f.recipients {
		cut := int64(0)
		if i == 1 {
			cut = 50_000
		}
		sc, sp, rc, rp := connect(t, f.sender, who, f.m.SessionID, cut)
		links = append(links, Link{Conn: sc, Peer: sp})
		dest := t.TempDir()
		rxs = append(rxs, rx{receiver(t, t.TempDir(), dest), rc, rp, dest})
	}
	errs := make([]error, 3)
	var wg sync.WaitGroup
	for i, x := range rxs {
		wg.Go(func() {
			_, errs[i] = x.r.Receive(context.Background(), x.conn, x.peer)
			x.conn.Close()
		})
	}
	var out map[string]error
	wg.Go(func() {
		out = f.s.SendAll(context.Background(), links)
		for _, l := range links {
			l.Conn.Close()
		}
	})
	wg.Wait()
	if errs[0] != nil || errs[2] != nil || errs[1] == nil {
		t.Fatalf("receiver errors: %v", errs)
	}
	if out[f.recipients[0].ID()] != nil || out[f.recipients[2].ID()] != nil || out[f.recipients[1].ID()] == nil {
		t.Fatalf("sender results: %v", out)
	}
	sameTree(t, payload, rxs[0].dest)
	sameTree(t, payload, rxs[2].dest)
	if ids, _ := journal.List(rxs[1].r.State); len(ids) != 1 {
		t.Fatal("failed recipient is not resumable")
	}
}

func TestSplitPartsAndSeeding(t *testing.T) {
	big := randBytes(300_000, 3)
	f := newFixture(t, "e2e", 2, Options{Parts: 3, Seeding: true}, map[string][]byte{"big.bin": big})
	if len(f.m.Parts) != 3 {
		t.Fatalf("parts = %d", len(f.m.Parts))
	}
	b, c := f.recipients[0], f.recipients[1]

	// B fetches part 0 only, from the sender.
	bState := t.TempDir()
	rb := receiver(t, bState, t.TempDir())
	rb.Part = 0
	f.sentChunks.Store(0)
	resB, err, _ := f.run(t, rb, b, 0)
	if err != nil || resB.Complete {
		t.Fatalf("part fetch: %v complete=%v", err, resB != nil && resB.Complete)
	}
	if got := f.sentChunks.Load(); got != int64(f.m.Parts[0].ChunkCount) {
		t.Fatalf("part 0 sent %d chunks, want %d", got, f.m.Parts[0].ChunkCount)
	}

	// B seeds part 0 to C (e2e: B re-wraps the content key for C).
	jb, err := journal.Open(bState, f.m.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	seeder := &Sender{Manifest: resB.Manifest, Encoded: resB.Encoded, Sig: resB.Sig, Key: resB.Key, Codec: codec(t), Seed: jb}
	cState, cDest := t.TempDir(), t.TempDir()
	rc := receiver(t, cState, cDest)
	rc.Part = 0
	sc, sp, rcConn, rp := connect(t, b, c, f.m.SessionID, 0)
	go func() { seeder.Serve(context.Background(), Link{Conn: sc, Peer: sp}); sc.Close() }()
	if _, err := rc.Receive(context.Background(), rcConn, rp); err != nil {
		t.Fatal("seeding:", err)
	}
	jb.Close()

	// C gets the remaining parts from the sender and reassembles losslessly.
	f.sentChunks.Store(0)
	rest := receiver(t, cState, cDest)
	res, err, _ := f.run(t, rest, c, 0)
	if err != nil || !res.Complete {
		t.Fatal(err)
	}
	if got, want := f.sentChunks.Load(), int64(len(f.m.Chunks)-f.m.Parts[0].ChunkCount); got != want {
		t.Fatalf("sender sent %d chunks to C, want %d (part 0 came from the seeder)", got, want)
	}
	got, _ := os.ReadFile(filepath.Join(cDest, "payload", "big.bin"))
	if !bytes.Equal(got, big) {
		t.Fatal("reassembled file differs")
	}
}

func TestSeedingRequiresOptIn(t *testing.T) {
	f := newFixture(t, "transport", 2, Options{}, map[string][]byte{"a": []byte("x")})
	// Recipient B tries to serve C without seeding enabled.
	seeder := &Sender{Manifest: f.m, Encoded: f.s.Encoded, Sig: f.s.Sig, Sources: f.s.Sources, Codec: codec(t)}
	sc, sp, rc, rp := connect(t, f.recipients[0], f.recipients[1], f.m.SessionID, 0)
	go func() { seeder.Serve(context.Background(), Link{Conn: sc, Peer: sp}); sc.Close() }()
	if _, err := receiver(t, t.TempDir(), t.TempDir()).Receive(context.Background(), rc, rp); !errors.Is(err, ErrBadOffer) {
		t.Fatalf("seeding accepted without opt-in: %v", err)
	}
}

func TestInlineText(t *testing.T) {
	sender, r := ident("sender"), ident("ra")
	m, err := PrepareText("héllo clipboard", "text/markdown", Options{Sender: party(sender), Recipients: []manifest.Party{party(r)}})
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := manifest.Encode(m)
	key, _ := secure.NewContentKey([]byte(m.SessionID))
	s := &Sender{Manifest: m, Encoded: enc, Sig: SignManifest(sender.Sign, enc), Key: key, Codec: codec(t)}
	f := &fixture{sender: sender, m: m, s: s}
	state := t.TempDir()
	res, rerr, serr := f.run(t, receiver(t, state, t.TempDir()), r, 0)
	if rerr != nil || serr != nil || res.Text == nil || res.Text.Data != "héllo clipboard" || res.Text.ContentType != "text/markdown" {
		t.Fatalf("%v %v %+v", rerr, serr, res)
	}
	if ents, _ := os.ReadDir(state); len(ents) != 0 {
		t.Fatal("text session left state behind")
	}
}

func TestSplitPartsBounds(t *testing.T) {
	var chunks []manifest.Chunk
	for range 10 {
		chunks = append(chunks, manifest.Chunk{Size: 100})
	}
	for _, tc := range []struct {
		n    int
		max  int64
		want int
	}{{3, 0, 3}, {10, 0, 10}, {0, 250, 5}, {1, 0, 1}} {
		parts, err := SplitParts(chunks, tc.n, tc.max)
		if err != nil || len(parts) != tc.want {
			t.Fatalf("%+v: %d parts, %v", tc, len(parts), err)
		}
		next := 0
		for _, p := range parts {
			if p.FirstChunk != next || p.ChunkCount == 0 {
				t.Fatalf("%+v: not contiguous: %+v", tc, parts)
			}
			next += p.ChunkCount
		}
		if next != len(chunks) {
			t.Fatalf("%+v: parts do not cover all chunks", tc)
		}
	}
	if _, err := SplitParts(chunks, 11, 0); err == nil {
		t.Fatal("more parts than chunks accepted")
	}
}

func TestSenderRestartResumesFromOutbox(t *testing.T) {
	f := newFixture(t, "e2e", 1, Options{}, payload)
	sState, rState, dest := t.TempDir(), t.TempDir(), t.TempDir()
	if err := SaveOutbox(sState, f.s); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(sState, "outbox", f.m.SessionID, "key")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", fi.Mode().Perm())
	}
	r := receiver(t, rState, dest)
	r.CheckpointEvery = 1
	f.run(t, r, f.recipients[0], 60_000) // interrupted

	// Sender "restarts": a fresh Sender from the outbox serves the rest.
	ids, _ := ListOutbox(sState)
	restored, err := LoadOutbox(sState, ids[0], codec(t))
	if err != nil {
		t.Fatal(err)
	}
	restored.Events = f.s.Events
	f.s = restored
	res, rerr, serr := f.run(t, receiver(t, rState, dest), f.recipients[0], 0)
	if rerr != nil || serr != nil || !res.Complete {
		t.Fatal(rerr, serr)
	}
	sameTree(t, payload, dest)
	RemoveOutbox(sState, ids[0])
	if ids, _ := ListOutbox(sState); len(ids) != 0 {
		t.Fatal("outbox not removed")
	}
}

func TestModeMismatchAndRelay(t *testing.T) {
	f := newFixture(t, "transport", 1, Options{}, map[string][]byte{"a": []byte("x")})
	state := t.TempDir()
	r := receiver(t, state, t.TempDir())
	r.Mode = secure.ModeE2E
	if _, err, _ := f.run(t, r, f.recipients[0], 0); !errors.Is(err, ErrBadOffer) {
		t.Fatalf("mode mismatch accepted: %v", err)
	}
	r = receiver(t, state, t.TempDir())
	r.Relay = true
	if _, err, _ := f.run(t, r, f.recipients[0], 0); !errors.Is(err, secure.ErrRelayNeedsE2E) {
		t.Fatalf("non-e2e session accepted over a relay: %v", err)
	}
	if ents, _ := os.ReadDir(state); len(ents) != 0 {
		t.Fatal("rejected session wrote state")
	}
}
