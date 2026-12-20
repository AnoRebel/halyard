package secure

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/identity"
)

var updateVectors = flag.Bool("update", false, "rewrite testdata/vectors.json")

// Vectors other implementations (browser, mobile) must reproduce: device
// IDs, the session handshake, content-key wrapping, chunk sealing, drops
// sealed to a device, and manifest signatures. Fixed inputs replace the
// random ones (keys, nonces). Every value is hex unless named otherwise.
type vectors struct {
	Identity struct {
		Seed, Public, ID string
	}
	Handshake struct {
		Session, SeedI, SeedR, EphPrivI, EphPrivR, ChannelBinding string
		PubI, PubR, EphPubI, EphPubR                              string
		TranscriptI, TranscriptR, SigI, SigR, PairKey             string
	}
	ContentKeyWrap struct {
		PairKey, Session, ContentKey, Wrapped string // wrapped = nonce || ciphertext
	}
	Chunk struct {
		ContentKey, Session string
		Index               uint64
		Flags               uint32
		Plain, Sealed       string // sealed = nonce || ciphertext
	}
	DropSeal struct {
		RecipientSeed, RecipientX25519Public, EphPriv, EphPub, Session, ContentKey, DeviceKey, Wrapped string
	}
	ManifestSignature struct {
		SenderSeed, Context, Manifest, Signature string
	}
}

func h(b []byte) string { return hex.EncodeToString(b) }

func fill(n int, v byte) []byte { return bytes.Repeat([]byte{v}, n) }

func sealFixed(key, nonce, plain, aad []byte, t *testing.T) []byte {
	t.Helper()
	ck, err := contentKey(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ck.aead.Seal(append([]byte(nil), nonce...), nonce, plain, aad)
}

func buildVectors(t *testing.T) vectors {
	var v vectors
	id := identity.FromSeed(fill(32, 1))
	v.Identity.Seed, v.Identity.Public, v.Identity.ID = h(fill(32, 1)), h(id.Public()), id.ID()

	// Handshake (initiator I, responder R).
	hs := &v.Handshake
	sid, cb := []byte("session-0001"), fill(32, 9)
	idI, idR := identity.FromSeed(fill(32, 2)), identity.FromSeed(fill(32, 3))
	ephI, _ := ecdh.X25519().NewPrivateKey(fill(32, 4))
	ephR, _ := ecdh.X25519().NewPrivateKey(fill(32, 5))
	tI := hsTranscript("I", sid, idI.Public(), ephI.PublicKey().Bytes(), idR.Public(), ephR.PublicKey().Bytes(), cb)
	tR := hsTranscript("R", sid, idI.Public(), ephI.PublicKey().Bytes(), idR.Public(), ephR.PublicKey().Bytes(), cb)
	shared, _ := ephI.ECDH(ephR.PublicKey())
	pk, err := derive(shared, sid, tI)
	if err != nil {
		t.Fatal(err)
	}
	*hs = struct {
		Session, SeedI, SeedR, EphPrivI, EphPrivR, ChannelBinding string
		PubI, PubR, EphPubI, EphPubR                              string
		TranscriptI, TranscriptR, SigI, SigR, PairKey             string
	}{h(sid), h(fill(32, 2)), h(fill(32, 3)), h(fill(32, 4)), h(fill(32, 5)), h(cb),
		h(idI.Public()), h(idR.Public()), h(ephI.PublicKey().Bytes()), h(ephR.PublicKey().Bytes()),
		h(tI), h(tR), h(idI.Sign(tI)), h(idR.Sign(tR)), h(pk)}

	// Content key wrapped for the pairwise key.
	ckey := fill(32, 6)
	a, _ := wrapAEAD(pk, sid)
	nonce := fill(12, 7)
	wrapped := a.Seal(append([]byte(nil), nonce...), nonce, ckey, sid)
	v.ContentKeyWrap.PairKey, v.ContentKeyWrap.Session, v.ContentKeyWrap.ContentKey, v.ContentKeyWrap.Wrapped = h(pk), h(sid), h(ckey), h(wrapped)

	// One chunk.
	ck, _ := contentKey(ckey, sid)
	plain := []byte("halyard chunk vector")
	v.Chunk.ContentKey, v.Chunk.Session, v.Chunk.Index, v.Chunk.Flags = h(ckey), h(sid), 3, FlagCompressed
	v.Chunk.Plain = h(plain)
	v.Chunk.Sealed = h(sealFixed(ckey, fill(12, 8), plain, ck.aad(3, FlagCompressed), t))

	// A drop sealed to a device.
	rcpt := identity.FromSeed(fill(32, 10))
	rx, _ := deviceX25519(rcpt.Public())
	eph, _ := ecdh.X25519().NewPrivateKey(fill(32, 11))
	sh, _ := eph.ECDH(rx)
	dk, _ := dropKey(sh, eph.PublicKey().Bytes(), rx.Bytes())
	da, _ := wrapAEAD(dk, sid)
	dn := fill(12, 12)
	v.DropSeal.RecipientSeed, v.DropSeal.RecipientX25519Public = h(fill(32, 10)), h(rx.Bytes())
	v.DropSeal.EphPriv, v.DropSeal.EphPub, v.DropSeal.Session = h(fill(32, 11)), h(eph.PublicKey().Bytes()), h(sid)
	v.DropSeal.ContentKey, v.DropSeal.DeviceKey = h(ckey), h(dk)
	v.DropSeal.Wrapped = h(da.Seal(append([]byte(nil), dn...), dn, ckey, sid))

	// Manifest signature (context || encoded manifest).
	man := []byte(`{"schema_version":1,"session_id":"session-0001"}`)
	v.ManifestSignature.SenderSeed, v.ManifestSignature.Context = h(fill(32, 2)), "halyard/manifest/v1|"
	v.ManifestSignature.Manifest = h(man)
	v.ManifestSignature.Signature = h(idI.Sign(append([]byte("halyard/manifest/v1|"), man...)))
	return v
}

func unhex(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVectors(t *testing.T) {
	v := buildVectors(t)
	// The vectors agree with the real (randomized) entry points.
	if k, err := Unwrap(unhex(t, v.ContentKeyWrap.PairKey), unhex(t, v.ContentKeyWrap.Session), unhex(t, v.ContentKeyWrap.Wrapped)); err != nil || h(k.Bytes()) != v.ContentKeyWrap.ContentKey {
		t.Fatal("content key wrap", err)
	}
	ck, _ := ContentKeyFromBytes(unhex(t, v.Chunk.ContentKey), unhex(t, v.Chunk.Session))
	if p, err := ck.OpenChunk(v.Chunk.Index, v.Chunk.Flags, unhex(t, v.Chunk.Sealed)); err != nil || h(p) != v.Chunk.Plain {
		t.Fatal("chunk", err)
	}
	rcpt := identity.FromSeed(unhex(t, v.DropSeal.RecipientSeed))
	if k, err := OpenFromDevice(rcpt, unhex(t, v.DropSeal.Session), unhex(t, v.DropSeal.EphPub), unhex(t, v.DropSeal.Wrapped)); err != nil || h(k.Bytes()) != v.DropSeal.ContentKey {
		t.Fatal("drop seal", err)
	}
	for _, s := range []struct{ pub, msg, sig string }{
		{v.Handshake.PubI, v.Handshake.TranscriptI, v.Handshake.SigI},
		{v.Handshake.PubR, v.Handshake.TranscriptR, v.Handshake.SigR},
	} {
		if !ed25519.Verify(unhex(t, s.pub), unhex(t, s.msg), unhex(t, s.sig)) {
			t.Fatal("handshake signature")
		}
	}

	b, _ := json.MarshalIndent(v, "", "  ")
	b = append(b, '\n')
	if *updateVectors {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile("testdata/vectors.json", b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile("testdata/vectors.json"); err != nil || !bytes.Equal(want, b) {
		t.Fatal("output differs from testdata/vectors.json (rerun with -update if the change is intended)")
	}
}
