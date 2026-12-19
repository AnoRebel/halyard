package secure

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

func newID(t *testing.T) identity.Identity {
	s := make([]byte, 32)
	rand.Read(s)
	return identity.FromSeed(s)
}

type rec struct {
	net.Conn
	log *bytes.Buffer
}

func (r rec) Write(p []byte) (int, error) { r.log.Write(p); return r.Conn.Write(p) }

type hsResult struct {
	sid  []byte
	peer Peer
	err  error
}

func handshake(t *testing.T, ini, res identity.Identity, expect ed25519.PublicKey, allow func([]byte, ed25519.PublicKey) bool, log *bytes.Buffer) (Peer, error, hsResult) {
	t.Helper()
	ca, cb := net.Pipe()
	defer ca.Close()
	defer cb.Close()
	if log == nil {
		log = new(bytes.Buffer)
	}
	ch := make(chan hsResult, 1)
	go func() {
		sid, p, err := Respond(rec{cb, log}, res, allow)
		cb.Close()
		ch <- hsResult{sid, p, err}
	}()
	p, err := Initiate(rec{ca, log}, ini, []byte("session-1"), expect)
	ca.Close()
	return p, err, <-ch
}

func TestHandshake(t *testing.T) {
	a, b := newID(t), newID(t)
	pa, err, rb := handshake(t, a, b, b.Public(), nil, nil)
	if err != nil || rb.err != nil {
		t.Fatalf("%v %v", err, rb.err)
	}
	if pa.ID != b.ID() || rb.peer.ID != a.ID() || string(rb.sid) != "session-1" {
		t.Fatal("wrong peers")
	}
	if !bytes.Equal(pa.PairKey, rb.peer.PairKey) || len(pa.PairKey) != 32 {
		t.Fatal("pair keys differ")
	}
}

func TestHandshakeRejectsWrongIdentity(t *testing.T) {
	a, b, c := newID(t), newID(t), newID(t)
	_, err, rb := handshake(t, a, b, c.Public(), nil, nil) // expected c, got b
	if !errors.Is(err, ErrAuth) || rb.err == nil {
		t.Fatalf("initiator=%v responder=%v", err, rb.err)
	}
	_, err, rb = handshake(t, a, b, nil, func([]byte, ed25519.PublicKey) bool { return false }, nil)
	if err == nil || !errors.Is(rb.err, ErrAuth) {
		t.Fatalf("not allowed: initiator=%v responder=%v", err, rb.err)
	}
}

func TestForwardSecrecy(t *testing.T) {
	a, b := newID(t), newID(t)
	var log bytes.Buffer
	p1, err, _ := handshake(t, a, b, nil, nil, &log)
	if err != nil {
		t.Fatal(err)
	}
	p2, _, _ := handshake(t, a, b, nil, nil, nil)
	if bytes.Equal(p1.PairKey, p2.PairKey) {
		t.Fatal("same key across sessions")
	}
	// Someone with both long-term seeds and the recording still cannot get
	// the key: the long-term keys only sign, and every attempt to use them as
	// key agreement keys against the recorded ephemerals misses.
	wire := log.Bytes()
	if bytes.Contains(wire, p1.PairKey) {
		t.Fatal("key on the wire")
	}
	for _, seed := range [][]byte{a.Seed(), b.Seed()} {
		priv, err := ecdh.X25519().NewPrivateKey(seed)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i+32 <= len(wire); i++ {
			pub, err := ecdh.X25519().NewPublicKey(wire[i : i+32])
			if err != nil {
				continue
			}
			s, err := priv.ECDH(pub)
			if err == nil && bytes.Equal(s, p1.PairKey) {
				t.Fatal("key derivable from long-term key")
			}
		}
	}
}

func TestContentKeyWrapAndChunks(t *testing.T) {
	sid := []byte("s")
	ck, err := NewContentKey(sid)
	if err != nil {
		t.Fatal(err)
	}
	pk1, pk2 := make([]byte, 32), make([]byte, 32)
	rand.Read(pk1)
	rand.Read(pk2)
	w1, _ := ck.Wrap(pk1)
	r1, err := Unwrap(pk1, sid, w1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Unwrap(pk2, sid, w1); err == nil {
		t.Fatal("unwrapped with another recipient's key")
	}
	plain := []byte("hello chunk")
	sealed := ck.SealChunk(7, 0, plain)
	got, err := r1.OpenChunk(7, 0, sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatal("round trip failed")
	}
	if bytes.Equal(ck.SealChunk(7, 0, plain), sealed) || bytes.Equal(ck.SealChunk(7, 0, plain)[:12], sealed[:12]) {
		t.Fatal("re-sealing must use a fresh nonce")
	}
	if _, err := r1.OpenChunk(7, FlagCompressed, sealed); err == nil {
		t.Fatal("opened with wrong flags")
	}
	if _, err := r1.OpenChunk(8, 0, sealed); err == nil {
		t.Fatal("opened at wrong index")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := r1.OpenChunk(7, 0, sealed); !errors.Is(err, ErrDecrypt) {
		t.Fatal("tampered chunk accepted")
	}
}

func TestTokens(t *testing.T) {
	var ts Tokens
	a, b := newID(t), newID(t)
	tok, _ := ts.Issue([]byte("s1"), a.Public())
	if err := ts.Check([]byte("s1"), a.Public(), tok); err != nil {
		t.Fatal(err)
	}
	if ts.Check([]byte("s2"), a.Public(), tok) == nil {
		t.Fatal("token valid for other session")
	}
	if ts.Check([]byte("s1"), b.Public(), tok) == nil {
		t.Fatal("token valid for other peer")
	}
	ts.End([]byte("s1"))
	if ts.Check([]byte("s1"), a.Public(), tok) == nil {
		t.Fatal("token valid after session ended")
	}
}

func TestModes(t *testing.T) {
	if m, _ := ParseMode(""); m != ModeE2E {
		t.Fatal("default must be e2e")
	}
	if _, err := ParseMode("plain"); err == nil {
		t.Fatal("bad mode accepted")
	}
	if ModeNone.CheckPath(true) == nil || ModeTransport.CheckPath(true) == nil || ModeE2E.CheckPath(true) != nil {
		t.Fatal("relay rule wrong")
	}
	if ModeNone.CheckPath(false) != nil {
		t.Fatal("none allowed on direct path")
	}
	if CheckMatch(ModeE2E, ModeNone) == nil {
		t.Fatal("mismatch accepted")
	}
}

type bound struct {
	net.Conn
	cb []byte
}

func (b bound) ChannelBinding() ([]byte, error) { return b.cb, nil }

// Each end sees its own TLS session when a machine in the middle terminates
// TLS; differing channel bindings must fail the handshake.
func TestHandshakeChannelBinding(t *testing.T) {
	a, b := newID(t), newID(t)
	for _, tc := range []struct {
		name       string
		cbA, cbB   []byte
		wantFailed bool
	}{
		{"same binding", []byte("tls-exporter-1"), []byte("tls-exporter-1"), false},
		{"different binding (middle)", []byte("tls-exporter-1"), []byte("tls-exporter-2"), true},
	} {
		ca, cb := net.Pipe()
		ch := make(chan error, 1)
		go func() {
			_, _, err := Respond(bound{cb, tc.cbB}, b, nil)
			cb.Close()
			ch <- err
		}()
		_, err := Initiate(bound{ca, tc.cbA}, a, []byte("s"), b.Public())
		ca.Close()
		rerr := <-ch
		if failed := err != nil || rerr != nil; failed != tc.wantFailed {
			t.Errorf("%s: initiator %v, responder %v", tc.name, err, rerr)
		}
	}
}

func TestHello(t *testing.T) {
	self := newID(t)
	for _, tc := range []struct {
		name         string
		cbSend, cbRd []byte
		wantErr      error
	}{
		{"same connection", []byte("exp-1"), []byte("exp-1"), nil},
		{"replayed on another connection", []byte("exp-1"), []byte("exp-2"), ErrAuth},
		{"no binding", nil, nil, ErrNoBinding},
	} {
		ca, cb := net.Pipe()
		go func() { SendHello(bound{ca, tc.cbSend}, self); ca.Close() }()
		pub, err := ReadHello(bound{cb, tc.cbRd})
		cb.Close()
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.wantErr)
		}
		if err == nil && !bytes.Equal(pub, self.Public()) {
			t.Errorf("%s: wrong key", tc.name)
		}
	}
}
