package rendezvous

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/proto"
)

// CreateDrop reserves a store-and-forward drop of size bytes, sealed to
// recipient (a device ID) or "" for a link drop.
func (c *Client) CreateDrop(ctx context.Context, size int64, recipient string, ttl time.Duration) (proto.DropCreated, error) {
	d, err := expect[*proto.DropCreated](c.request(ctx, proto.DropCreate{Size: size, Recipient: recipient, TTLSeconds: int(ttl / time.Second)}))
	if err != nil {
		return proto.DropCreated{}, err
	}
	return *d, nil
}

// ListDrops returns the complete drops sealed to this device.
func (c *Client) ListDrops(ctx context.Context) ([]proto.DropInfo, error) {
	d, err := expect[*proto.Drops](c.request(ctx, proto.DropList{}))
	if err != nil {
		return nil, err
	}
	return d.Drops, nil
}

// DeleteDrop deletes a drop this device uploaded or that is sealed to it.
func (c *Client) DeleteDrop(ctx context.Context, id string) error {
	_, err := expect[*proto.DropDeleted](c.request(ctx, proto.DropDelete{ID: id}))
	return err
}

// dropRetries is how many failed requests in a row an upload or download
// survives before giving up; any progress resets the count.
const dropRetries = 5

func client(hc *http.Client) *http.Client {
	if hc == nil {
		return http.DefaultClient
	}
	return hc
}

func httpErr(r *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(r.Body, 512))
	return fmt.Errorf("%s: %s", r.Status, strings.TrimSpace(string(b)))
}

// UploadDrop sends size bytes from r to a reserved drop with the tus 1.0.0
// core protocol, resuming after errors from the offset the server reports.
func UploadDrop(ctx context.Context, hc *http.Client, d proto.DropCreated, r io.ReaderAt, size int64, progress func(sent int64)) error {
	hc = client(hc)
	fails := 0
	retry := func(err error) error {
		if fails++; fails >= dropRetries || ctx.Err() != nil {
			return fmt.Errorf("upload: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(fails) * time.Second):
		}
		return nil
	}
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodHead, d.URL, nil)
		req.Header.Set("Authorization", "Bearer "+d.Token)
		req.Header.Set("Tus-Resumable", "1.0.0")
		res, err := hc.Do(req)
		if err != nil {
			if err := retry(err); err != nil {
				return err
			}
			continue
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("upload: %s", res.Status)
		}
		off, err := strconv.ParseInt(res.Header.Get("Upload-Offset"), 10, 64)
		if err != nil || off > size {
			return errors.New("upload: server reported an invalid offset")
		}
		if progress != nil {
			progress(off)
		}
		if off == size {
			return nil
		}
		req, _ = http.NewRequestWithContext(ctx, http.MethodPatch, d.URL, io.NewSectionReader(r, off, size-off))
		req.ContentLength = size - off
		req.Header.Set("Authorization", "Bearer "+d.Token)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Content-Type", "application/offset+octet-stream")
		req.Header.Set("Upload-Offset", strconv.FormatInt(off, 10))
		res, err = hc.Do(req)
		if err == nil {
			if res.StatusCode == http.StatusNoContent {
				res.Body.Close()
				fails = 0
				continue
			}
			err = httpErr(res)
			res.Body.Close()
			if res.StatusCode < 500 && res.StatusCode != http.StatusConflict {
				return fmt.Errorf("upload: %w", err) // quota, auth, gone: retrying will not help
			}
		}
		if err := retry(err); err != nil {
			return err
		}
	}
}

// DownloadDrop fetches a complete drop into path, resuming a partial file
// with a Range request.
func DownloadDrop(ctx context.Context, hc *http.Client, dropURL, path string, progress func(got, total int64)) error {
	hc = client(hc)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	fails := 0
	for {
		have, err := f.Seek(0, io.SeekEnd)
		if err != nil {
			return err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, dropURL, nil)
		if have > 0 {
			req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
		}
		res, err := hc.Do(req)
		if err == nil {
			switch res.StatusCode {
			case http.StatusOK: // whole body: start over
				f.Truncate(0)
				f.Seek(0, io.SeekStart)
				have = 0
			case http.StatusPartialContent:
			case http.StatusRequestedRangeNotSatisfiable: // already complete
				res.Body.Close()
				return nil
			default:
				err = httpErr(res)
				res.Body.Close()
				return fmt.Errorf("download: %w", err)
			}
			var n int64
			total := int64(-1)
			if res.ContentLength >= 0 {
				total = have + res.ContentLength
			}
			n, err = io.Copy(f, &progressReader{res.Body, have, total, progress})
			res.Body.Close()
			if err == nil {
				return f.Sync()
			}
			if n > 0 {
				fails = 0
			}
		}
		if fails++; fails >= dropRetries || ctx.Err() != nil {
			return fmt.Errorf("download: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(fails) * time.Second):
		}
	}
}

type progressReader struct {
	r     io.Reader
	n     int64
	total int64 // -1 when unknown
	tell  func(got, total int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	if p.tell != nil && n > 0 {
		p.tell(p.n, p.total)
	}
	return n, err
}

// DropLink is the link to share for a link drop: the server's web address,
// the drop's ID, and the content key in the fragment (browsers never send
// fragments to servers).
func DropLink(dropURL string, key []byte) (string, error) {
	base, id, ok := strings.Cut(dropURL, "/v1/drops/")
	if !ok || id == "" {
		return "", fmt.Errorf("not a drop URL: %s", dropURL)
	}
	return base + "/d/" + id + "#" + base64.RawURLEncoding.EncodeToString(key), nil
}

// ParseDropLink splits a drop link into the drop's download URL and its key.
func ParseDropLink(link string) (dropURL string, key []byte, err error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", nil, fmt.Errorf("not a drop link: %s", link)
	}
	id, ok := strings.CutPrefix(u.Path, "/d/")
	if !ok || id == "" || strings.Contains(id, "/") {
		return "", nil, errors.New("not a drop link: the path should be /d/ID")
	}
	if key, err = base64.RawURLEncoding.DecodeString(u.Fragment); err != nil || len(key) != 32 {
		return "", nil, errors.New("the drop link's key (after #) is missing or damaged")
	}
	u.Path, u.Fragment, u.RawQuery = "/v1/drops/"+id, "", ""
	return u.String(), key, nil
}
