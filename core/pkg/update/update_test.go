package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"testing"
)

func signed(t *testing.T, data []byte) (ed25519.PublicKey, Artifact) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	a, err := Sign(priv, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return pub, a
}

func TestSignVerify(t *testing.T) {
	data := []byte("halyard 1.2.3 for linux/amd64")
	pub, a := signed(t, data)
	if a.Size != int64(len(data)) || a.DigestAlgo != "sha256" || a.SignatureAlgo != "ed25519" {
		t.Fatalf("artifact: %+v", a)
	}
	if err := Verify(pub, a, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRejects(t *testing.T) {
	data := []byte("halyard 1.2.3 for linux/amd64")
	pub, a := signed(t, data)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	tampered := bytes.Clone(data)
	tampered[0] ^= 1
	otherDigest := a
	_, b := signed(t, []byte("something else"))
	otherDigest.Digest = b.Digest // a valid digest, but not what was signed

	for name, c := range map[string]struct {
		pub  ed25519.PublicKey
		a    Artifact
		data []byte
		want error
	}{
		"tampered artifact": {pub, a, tampered, ErrTampered},
		"truncated":         {pub, a, data[:10], ErrTampered},
		"missing signature": {pub, func() Artifact { x := a; x.Signature = ""; return x }(), data, ErrUnsigned},
		"missing digest":    {pub, func() Artifact { x := a; x.Digest = ""; return x }(), data, ErrUnsigned},
		"wrong key":         {other, a, data, ErrSignature},
		"swapped digest":    {pub, otherDigest, data, ErrSignature},
		"garbled signature": {pub, func() Artifact { x := a; x.Signature = "!!"; return x }(), data, ErrSignature},
		"no key pinned":     {nil, a, data, nil},
		"other algorithm":   {pub, func() Artifact { x := a; x.SignatureAlgo = "ecdsa-p256"; return x }(), data, nil},
	} {
		err := Verify(c.pub, c.a, bytes.NewReader(c.data))
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}

func TestPickAndKey(t *testing.T) {
	m := Manifest{Artifacts: []Artifact{{URL: "a", Platform: "linux", Arch: "amd64"}, {URL: "b", Platform: "darwin"}, {URL: "c"}}}
	for _, c := range []struct{ goos, goarch, want string }{{"linux", "amd64", "a"}, {"darwin", "arm64", "b"}, {"windows", "amd64", "c"}, {"linux", "arm64", "c"}} {
		if got, ok := m.Pick(c.goos, c.goarch); !ok || got.URL != c.want {
			t.Errorf("Pick(%s, %s) = %q", c.goos, c.goarch, got.URL)
		}
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	if k, err := ParsePublicKey(base64.StdEncoding.EncodeToString(pub) + "\n"); err != nil || !k.Equal(pub) {
		t.Fatalf("ParsePublicKey: %v", err)
	}
	if _, err := ParsePublicKey("c2hvcnQ="); err == nil {
		t.Fatal("short key accepted")
	}
}

// The release key as `wails3 updater genkey` writes it is accepted whole or
// as its base64 body, and both mean the same key as the raw form.
func TestParsePublicKeyForms(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(nil)
	der, _ := x509.MarshalPKIXPublicKey(pub)
	body := base64.StdEncoding.EncodeToString(der)
	pemText := "-----BEGIN PUBLIC KEY-----\n" + body + "\n-----END PUBLIC KEY-----\n"
	for _, s := range []string{base64.StdEncoding.EncodeToString(pub), body, pemText} {
		k, err := ParsePublicKey(s)
		if err != nil || !k.Equal(pub) {
			t.Errorf("%.20q: %v", s, err)
		}
	}
	rsa := "MFwwDQYJKoZIhvcNAQEBBQADSwAwSAJBAL7p2V9wK9Mm9yGJ1u1n2s4xQGmQyEN0fLqf2sF1ZcTjJmD0Z2l3oQ1nHqG8B4i6cRrj1oQe9Bqk7nqL7mY5H0sCAwEAAQ=="
	for _, s := range []string{"", "not base64", base64.StdEncoding.EncodeToString(pub[:31]), rsa} {
		if _, err := ParsePublicKey(s); err == nil {
			t.Errorf("%.20q accepted", s)
		}
	}
}
