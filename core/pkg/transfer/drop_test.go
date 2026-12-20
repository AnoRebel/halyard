package transfer

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestDrops(t *testing.T) {
	writeDrop := func(f *fixture, to []byte) []byte {
		t.Helper()
		var b bytes.Buffer
		if err := f.s.WriteDrop(&b, to); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}

	t.Run("link", func(t *testing.T) {
		f := newFixture(t, "e2e", 0, Options{Drop: true}, payload)
		drop := writeDrop(f, nil)
		if bytes.Contains(drop, []byte("compressible line")) {
			t.Fatal("plaintext in the drop")
		}
		dest := t.TempDir()
		res, err := receiver(t, t.TempDir(), dest).ReceiveDrop(context.Background(), bytes.NewReader(drop), f.s.Key.Bytes(), nil)
		if err != nil || !res.Complete {
			t.Fatal(err)
		}
		sameTree(t, payload, dest)
		wrong := make([]byte, 32)
		if _, err := receiver(t, t.TempDir(), t.TempDir()).ReceiveDrop(context.Background(), bytes.NewReader(drop), wrong, nil); !errors.Is(err, ErrBadDrop) {
			t.Fatal("wrong key:", err)
		}
	})

	t.Run("sealed", func(t *testing.T) {
		f := newFixture(t, "e2e", 1, Options{Drop: true}, payload)
		bob := f.recipients[0]
		drop := writeDrop(f, bob.Public())
		dest := t.TempDir()
		if _, err := receiver(t, t.TempDir(), dest).ReceiveDrop(context.Background(), bytes.NewReader(drop), nil, &bob); err != nil {
			t.Fatal(err)
		}
		sameTree(t, payload, dest)
		eve := ident("eve")
		if _, err := receiver(t, t.TempDir(), t.TempDir()).ReceiveDrop(context.Background(), bytes.NewReader(drop), nil, &eve); !errors.Is(err, ErrBadDrop) {
			t.Fatal("another device:", err)
		}
		if _, err := receiver(t, t.TempDir(), t.TempDir()).ReceiveDrop(context.Background(), bytes.NewReader(drop), f.s.Key.Bytes(), nil); !errors.Is(err, ErrBadDrop) {
			t.Fatal("sealed drop opened as a link drop")
		}
	})

	t.Run("damaged", func(t *testing.T) {
		f := newFixture(t, "e2e", 0, Options{Drop: true}, payload)
		drop := writeDrop(f, nil)
		for name, mut := range map[string]func([]byte) []byte{
			"flipped byte": func(b []byte) []byte { b = bytes.Clone(b); b[len(b)-10] ^= 1; return b },
			"truncated":    func(b []byte) []byte { return b[:len(b)-100] },
			"signature": func(b []byte) []byte {
				b = bytes.Clone(b)
				i := bytes.Index(b, []byte(`"session_id"`))
				b[i+15] ^= 1
				return b
			},
			"magic": func(b []byte) []byte { return append([]byte("HLYDROP2"), b[8:]...) },
		} {
			state, dest := t.TempDir(), t.TempDir()
			_, err := receiver(t, state, dest).ReceiveDrop(context.Background(), bytes.NewReader(mut(drop)), f.s.Key.Bytes(), nil)
			if !errors.Is(err, ErrBadDrop) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})

	t.Run("not a drop manifest", func(t *testing.T) {
		f := newFixture(t, "e2e", 1, Options{}, payload)
		if err := f.s.WriteDrop(&bytes.Buffer{}, nil); err == nil {
			t.Fatal("wrote a drop from a live-session manifest")
		}
	})
}
