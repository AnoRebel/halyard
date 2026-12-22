// Package update describes and verifies Halyard releases. The format is the
// Wails updater's endpoint manifest (schema 1), so the desktop app reads it
// with Wails while the CLI verifies it here without importing Wails: each
// artifact carries the SHA-256 digest of its bytes and an Ed25519 signature
// over that digest, and clients pin the public key (signatures mandatory).
package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"strings"
)

// SchemaVersion is the manifest schema this package writes and reads.
const SchemaVersion = 1

// Algorithms written into every artifact (the Wails names).
const (
	DigestAlgo    = "sha256"
	SignatureAlgo = "ed25519"
)

// Manifest is one channel's latest release, with an artifact per platform.
type Manifest struct {
	SchemaVersion int            `json:"schemaVersion"`
	Version       string         `json:"version"`
	Channel       string         `json:"channel,omitempty"`
	Name          string         `json:"name,omitempty"`
	Notes         string         `json:"notes,omitempty"`
	PublishedAt   string         `json:"publishedAt,omitempty"` // RFC 3339
	Artifacts     []Artifact     `json:"artifacts"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

// Artifact is one downloadable file. URL may be relative to the manifest.
type Artifact struct {
	URL           string `json:"url"`
	Filename      string `json:"filename,omitempty"`
	Filetype      string `json:"filetype,omitempty"`
	Size          int64  `json:"size,omitempty"`
	Platform      string `json:"platform,omitempty"` // GOOS; empty matches any
	Arch          string `json:"arch,omitempty"`     // GOARCH; empty matches any
	DigestAlgo    string `json:"digestAlgo"`
	Digest        string `json:"digest"` // base64
	SignatureAlgo string `json:"signatureAlgo"`
	Signature     string `json:"signature"` // base64, over the raw digest
}

// Errors from Verify.
var (
	ErrUnsigned  = errors.New("update: the release is not signed")
	ErrTampered  = errors.New("update: the download does not match the signed release")
	ErrSignature = errors.New("update: the release signature is not valid for this key")
)

// Sign reads an artifact and returns it described and signed: digest,
// signature, and size. The caller fills in URL, filename and platform.
func Sign(key ed25519.PrivateKey, r io.Reader) (Artifact, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return Artifact{}, err
	}
	d := h.Sum(nil)
	return Artifact{Size: n, DigestAlgo: DigestAlgo, Digest: base64.StdEncoding.EncodeToString(d),
		SignatureAlgo: SignatureAlgo, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, d))}, nil
}

// Verify checks a downloaded artifact against its signed description with
// the pinned key: the signature must be present and valid over the digest,
// and the bytes must hash to that digest. It reads r to the end.
func Verify(pub ed25519.PublicKey, a Artifact, r io.Reader) error {
	if a.Signature == "" || a.Digest == "" {
		return ErrUnsigned
	}
	if !strings.EqualFold(a.DigestAlgo, DigestAlgo) || !strings.EqualFold(a.SignatureAlgo, SignatureAlgo) {
		return fmt.Errorf("update: unsupported algorithms %q/%q", a.DigestAlgo, a.SignatureAlgo)
	}
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("update: no valid public key pinned")
	}
	want, err1 := base64.StdEncoding.DecodeString(a.Digest)
	sig, err2 := base64.StdEncoding.DecodeString(a.Signature)
	if err1 != nil || err2 != nil || len(want) != sha256.Size {
		return ErrSignature
	}
	if !ed25519.Verify(pub, want, sig) {
		return ErrSignature
	}
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(h.Sum(nil), want) != 1 || (a.Size > 0 && n != a.Size) {
		return ErrTampered
	}
	return nil
}

// Pick returns the first artifact for goos/goarch (empty fields match any),
// as the Wails endpoint provider does.
func (m *Manifest) Pick(goos, goarch string) (Artifact, bool) {
	for _, a := range m.Artifacts {
		if (a.Platform == "" || strings.EqualFold(a.Platform, goos)) && (a.Arch == "" || strings.EqualFold(a.Arch, goarch)) {
			return a, true
		}
	}
	return Artifact{}, false
}

// ParsePublicKey reads a pinned key: base64 of the raw 32 bytes, or the
// key as `wails3 updater genkey` writes it (a PEM public key, or just its
// base64 body, which fits in -ldflags).
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	bad := errors.New("update: a public key is base64 of 32 bytes, or an Ed25519 PEM public key")
	s = strings.TrimSpace(s)
	var b []byte
	if blk, _ := pem.Decode([]byte(s)); blk != nil {
		b = blk.Bytes
	} else if d, err := base64.StdEncoding.DecodeString(s); err == nil {
		b = d
	} else {
		return nil, bad
	}
	if len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	k, err := x509.ParsePKIXPublicKey(b)
	if pub, ok := k.(ed25519.PublicKey); err == nil && ok {
		return pub, nil
	}
	return nil, bad
}
