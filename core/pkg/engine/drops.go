package engine

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/proto"
	"github.com/AnoRebel/halyard/core/pkg/rendezvous"
	"github.com/AnoRebel/halyard/core/pkg/secure"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
)

// ErrNoServer is returned by drop operations that need a server.
var ErrNoServer = errors.New("drops need a server: use --server (or HALYARD_SERVER)")

// DropRequest describes a store-and-forward drop to upload.
type DropRequest struct {
	Paths       []string
	Text        string
	ContentType string
	// To is a paired device (name or ID) to seal the drop to; "" makes a
	// link drop that anyone with the link can open.
	To            string
	TTL           time.Duration // 0: the server's default
	NoCompression bool
	Progress      func(sent, total int64)
}

// DropResult is an uploaded drop.
type DropResult struct {
	ID      string    `json:"id"`
	Session string    `json:"session"`
	To      string    `json:"to,omitempty"`   // device ID of a sealed drop
	Link    string    `json:"link,omitempty"` // link drops: share this; it holds the key
	Size    int64     `json:"size"`
	Expires time.Time `json:"expires"`
}

func (e *Engine) dropDir() (string, error) {
	d := filepath.Join(e.cfg.StateDir, "drops")
	return d, os.MkdirAll(d, 0o700)
}

// SendDrop packs files or text into an encrypted drop and uploads it to the
// server, where it waits for the recipient. It needs UseRendezvous.
func (e *Engine) SendDrop(ctx context.Context, req DropRequest) (DropResult, error) {
	if e.rendezvous() == nil {
		return DropResult{}, ErrNoServer
	}
	if (len(req.Paths) == 0) == (req.Text == "") {
		return DropResult{}, errors.New("drop either files/directories or text")
	}
	o := transfer.Options{Sender: manifest.Party{ID: e.id.ID(), Key: e.id.Public()}, Mode: string(secure.ModeE2E),
		Compression: !req.NoCompression, Drop: true, Params: e.cfg.Chunking, Open: e.cfg.OpenSource}
	var to ed25519.PublicKey
	var res DropResult
	if req.To != "" {
		p, err := e.peers.Find(req.To)
		if err != nil {
			return DropResult{}, err
		}
		o.Recipients, to, res.To = []manifest.Party{{ID: p.ID, Key: p.Key}}, p.Key, p.ID
	}
	var m *manifest.Manifest
	var src transfer.Sources
	var err error
	if req.Text != "" {
		m, err = transfer.PrepareText(req.Text, req.ContentType, o)
	} else {
		m, src, _, err = transfer.Prepare(req.Paths, o)
	}
	if err != nil {
		return DropResult{}, err
	}
	enc, err := manifest.Encode(m)
	if err != nil {
		return DropResult{}, err
	}
	s := &transfer.Sender{Manifest: m, Encoded: enc, Sig: transfer.SignManifest(e.id.Sign, enc), Sources: src, Codec: e.codec, Open: e.cfg.OpenSource}
	if s.Key, err = secure.NewContentKey([]byte(m.SessionID)); err != nil {
		return DropResult{}, err
	}
	dir, err := e.dropDir()
	if err != nil {
		return DropResult{}, err
	}
	// ponytail: the packed drop is a temporary copy; an upload interrupted by
	// exiting starts over (retries within one run resume)
	f, err := os.CreateTemp(dir, "upload-*")
	if err != nil {
		return DropResult{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := s.WriteDrop(f, to); err != nil {
		return DropResult{}, err
	}
	size, err := f.Seek(0, 2)
	if err != nil {
		return DropResult{}, err
	}
	d, err := e.rendezvous().CreateDrop(ctx, size, res.To, req.TTL)
	if err != nil {
		return DropResult{}, err
	}
	started := time.Now()
	var progress func(int64)
	if req.Progress != nil {
		progress = func(n int64) { req.Progress(n, size) }
	}
	if err := rendezvous.UploadDrop(ctx, nil, d, f, size, progress); err != nil {
		e.rendezvous().DeleteDrop(context.WithoutCancel(ctx), d.ID)
		e.recordDrop("send", started, m, err)
		return DropResult{}, err
	}
	e.recordDrop("send", started, m, nil)
	res.ID, res.Session, res.Size, res.Expires = d.ID, m.SessionID, size, d.Expires
	if to == nil {
		if res.Link, err = rendezvous.DropLink(d.URL, s.Key.Bytes()); err != nil {
			return DropResult{}, err
		}
	}
	return res, nil
}

// ListDrops lists drops sealed to this device that wait on the server.
func (e *Engine) ListDrops(ctx context.Context) ([]proto.DropInfo, error) {
	if e.rendezvous() == nil {
		return nil, ErrNoServer
	}
	return e.rendezvous().ListDrops(ctx)
}

// DeleteDrop deletes a drop this device uploaded or that is sealed to it.
func (e *Engine) DeleteDrop(ctx context.Context, id string) error {
	if e.rendezvous() == nil {
		return ErrNoServer
	}
	return e.rendezvous().DeleteDrop(ctx, id)
}

// DropFetch says which drop to receive and where.
type DropFetch struct {
	// Ref is a drop link (https://host/d/ID#KEY; no server connection
	// needed) or the ID, or a unique prefix, of a drop sealed to this device.
	Ref       string
	Dest      string
	Collision journal.Collision
	Accept    func(m *manifest.Manifest) bool
	Progress  func(got, total int64) // total is -1 when unknown
}

// ReceiveDrop downloads a drop, decrypts it into Dest, and for a drop sealed
// to this device deletes it from the server. An interrupted download
// resumes the next time.
func (e *Engine) ReceiveDrop(ctx context.Context, f DropFetch) (*transfer.Result, error) {
	var url string
	var key []byte
	var self = &e.id
	if strings.Contains(f.Ref, "/d/") {
		var err error
		if url, key, err = rendezvous.ParseDropLink(f.Ref); err != nil {
			return nil, err
		}
		self = nil
	} else {
		if e.rendezvous() == nil {
			return nil, ErrNoServer
		}
		ds, err := e.rendezvous().ListDrops(ctx)
		if err != nil {
			return nil, err
		}
		var found []proto.DropInfo
		for _, d := range ds {
			if strings.HasPrefix(d.ID, f.Ref) {
				found = append(found, d)
			}
		}
		switch len(found) {
		case 0:
			return nil, fmt.Errorf("no drop %q waits for this device (see \"halyard drop list\")", f.Ref)
		case 1:
			url = found[0].URL
		default:
			return nil, fmt.Errorf("%q matches %d drops; give more of the ID", f.Ref, len(found))
		}
	}
	dir, err := e.dropDir()
	if err != nil {
		return nil, err
	}
	started := time.Now()
	h := sha256.Sum256([]byte(url))
	part := filepath.Join(dir, "download-"+hex.EncodeToString(h[:8]))
	if err := rendezvous.DownloadDrop(ctx, nil, url, part, f.Progress); err != nil {
		e.recordDrop("receive", started, nil, err)
		return nil, err
	}
	file, err := os.Open(part)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	r := &transfer.Receiver{State: e.cfg.StateDir, Dest: f.Dest, Codec: e.codec, Events: &e.raw,
		Collision: f.Collision, Accept: f.Accept, Part: -1}
	res, err := r.ReceiveDrop(ctx, file, key, self)
	if err != nil {
		if errors.Is(err, transfer.ErrBadDrop) {
			os.Remove(part) // damaged or not for us: a retry downloads afresh
		}
		e.recordDrop("receive", started, nil, err)
		return nil, err
	}
	os.Remove(part)
	e.recordDrop("receive", started, res.Manifest, nil)
	if self != nil {
		_, id, _ := strings.Cut(url, "/v1/drops/")
		if err := e.rendezvous().DeleteDrop(ctx, id); err != nil {
			return res, fmt.Errorf("received, but could not delete it from the server: %w", err)
		}
	}
	return res, nil
}
