package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/AnoRebel/halyard/core/pkg/changelog"
)

// ErrNoChangelog means the release names no signed changelog.
var ErrNoChangelog = errors.New("update: the release has no signed changelog")

// maxChangelog caps a changelog download.
const maxChangelog = 8 << 20

// ChangelogArtifact is the release's signed changelog file, if it names one
// (metadata.changelog: url, digest and signature as for any artifact).
func (m *Manifest) ChangelogArtifact() (Artifact, bool) {
	raw, ok := m.Metadata["changelog"]
	if !ok {
		return Artifact{}, false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return Artifact{}, false
	}
	var a Artifact
	if json.Unmarshal(b, &a) != nil || a.URL == "" {
		return Artifact{}, false
	}
	return a, true
}

// FetchChangelog downloads the release's changelog and returns it only if it
// verifies with the pinned key as the one of m's version of product on
// channel: its "Action required" steps tell people what to do, so an
// unverified one, or an older release's, must never be shown.
func FetchChangelog(ctx context.Context, client *http.Client, manifestURL string, m *Manifest, pub ed25519.PublicKey, product, channel string) (*changelog.Changelog, error) {
	a, ok := m.ChangelogArtifact()
	if !ok {
		return nil, ErrNoChangelog
	}
	if a.Signature == "" {
		return nil, ErrUnsigned
	}
	if err := m.VerifyRelease(pub, product, channel, changelogTarget, a); err != nil {
		return nil, err
	}
	base, err := url.Parse(manifestURL)
	if err != nil {
		return nil, err
	}
	ref, err := url.Parse(a.URL)
	if err != nil {
		return nil, err
	}
	resp, err := get(ctx, client, base.ResolveReference(ref).String())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxChangelog+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxChangelog {
		return nil, ErrTampered
	}
	if err := Verify(pub, a, bytes.NewReader(body)); err != nil {
		return nil, err
	}
	var c changelog.Changelog
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("update: the changelog: %w", err)
	}
	return &c, nil
}
