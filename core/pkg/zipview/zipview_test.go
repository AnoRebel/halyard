package zipview

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const block = 4096

// holed is a file of which only some blocks have arrived.
type holed struct {
	data []byte
	have map[int64]bool
}

func (h *holed) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(h.data)) {
		return 0, io.EOF
	}
	end := min(off+int64(len(p)), int64(len(h.data)))
	for b := off / block; b*block < end; b++ {
		if !h.have[b] {
			return 0, fmt.Errorf("block %d: %w", b, ErrMissing)
		}
	}
	n := copy(p, h.data[off:end])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (h *holed) get(rs []Range) {
	for _, r := range rs {
		for b := r.Off / block; b*block < r.Off+r.Len; b++ {
			h.have[b] = true
		}
	}
}

func open(t testing.TB, h *holed) (*Archive, error) {
	t.Helper()
	o := NewOpener(h, int64(len(h.data)))
	for range 20 {
		a, need, err := o.Open()
		if err != nil || a != nil {
			return a, err
		}
		h.get(need)
	}
	t.Fatal("still not open after 20 rounds")
	return nil, nil
}

func unpack(t testing.TB, h *holed, a *Archive, i int) ([]byte, error) {
	t.Helper()
	for range 5 {
		need, err := a.Need([]int{i})
		if err != nil {
			return nil, err
		}
		if len(need) == 0 {
			var b bytes.Buffer
			err := a.Unpack(i, "", &b)
			return b.Bytes(), err
		}
		h.get(need)
	}
	t.Fatal("still not there after 5 rounds")
	return nil, nil
}

func noise(n int) []byte {
	r := rand.New(rand.NewPCG(1, uint64(n)))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

type item struct {
	h    zip.FileHeader
	data []byte
}

func build(t testing.TB, items ...item) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, it := range items {
		f, err := w.CreateHeader(&it.h)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(it.data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestOneFileFromALargeArchive(t *testing.T) {
	small := noise(10_000)
	data := build(t,
		item{zip.FileHeader{Name: "big.bin", Method: zip.Store}, noise(3_000_000)},
		item{zip.FileHeader{Name: "dir/"}, nil},
		item{zip.FileHeader{Name: "dir/small.bin", Method: zip.Deflate}, small},
		item{zip.FileHeader{Name: "big2.bin", Method: zip.Store}, noise(3_000_000)})
	for name, prefix := range map[string][]byte{"plain": nil, "something in front": noise(50_000)} {
		h := &holed{append(slices.Clone(prefix), data...), map[int64]bool{}}
		a, err := open(t, h)
		if err != nil {
			t.Fatal(name, err)
		}
		if len(a.Entries) != 3 || a.Entries[1].Path != "dir/small.bin" || a.Entries[1].Size != int64(len(small)) {
			t.Fatalf("%s: %+v", name, a.Entries)
		}
		got, err := unpack(t, h, a, 1)
		if err != nil || !bytes.Equal(got, small) {
			t.Fatalf("%s: %d bytes, %v", name, len(got), err)
		}
		if n := len(h.have) * block; n > 100_000 {
			t.Fatalf("%s: fetched %d bytes for a 10 KB file", name, n)
		}
	}
}

func TestRefusedEntries(t *testing.T) {
	link := zip.FileHeader{Name: "link"}
	link.SetMode(fs.ModeSymlink | 0o777)
	data := build(t,
		item{zip.FileHeader{Name: "../up.txt"}, []byte("x")},
		item{zip.FileHeader{Name: "/etc/passwd"}, []byte("x")},
		item{zip.FileHeader{Name: `..\up.txt`}, []byte("x")},
		item{zip.FileHeader{Name: "C:/x"}, []byte("x")},
		item{link, []byte("/etc")},
		item{zip.FileHeader{Name: "./fine.txt"}, []byte("fine")},
		item{zip.FileHeader{Name: `sub\fine.txt`}, []byte("fine")})
	h := &holed{data, map[int64]bool{}}
	a, err := open(t, h)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{RefusedName, RefusedName, RefusedName, RefusedName, RefusedLink, "", ""}
	for i, e := range a.Entries {
		if e.Refused != want[i] {
			t.Errorf("%s: refused %q, want %q", e.Path, e.Refused, want[i])
		}
		if e.Refused != "" {
			if _, err := a.Need([]int{i}); err == nil {
				t.Errorf("%s: could be taken", e.Path)
			}
			if err := a.Unpack(i, "", io.Discard); err == nil {
				t.Errorf("%s: was unpacked", e.Path)
			}
		}
	}
	if a.Entries[5].Path != "fine.txt" || a.Entries[6].Path != "sub/fine.txt" {
		t.Fatalf("%+v", a.Entries[5:])
	}
}

func TestWholeOnly(t *testing.T) {
	data := build(t, item{zip.FileHeader{Name: "a.txt"}, []byte("text")})
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"cut":     {data[:len(data)-30], ErrDamaged},
		"not zip": {noise(200_000), ErrDamaged},
		"empty":   {nil, ErrDamaged},
	} {
		if _, err := open(t, &holed{c.data, map[int64]bool{}}); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}

// An entry that says it is small and isn't, and one that was changed.
func TestLyingEntries(t *testing.T) {
	data := build(t, item{zip.FileHeader{Name: "bomb", Method: zip.Deflate}, make([]byte, 1<<20)})
	small := slices.Clone(data)
	binary.LittleEndian.PutUint32(small[bytes.Index(small, []byte("PK\x01\x02"))+24:], 100)
	h := &holed{small, map[int64]bool{}}
	a, err := open(t, h)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := unpack(t, h, a, 0); err == nil || len(got) > 100 {
		t.Fatalf("unpacked %d bytes of a file that states 100: %v", len(got), err)
	}

	data = build(t, item{zip.FileHeader{Name: "a", Method: zip.Store}, []byte("the original text")})
	copy(data[bytes.Index(data, []byte("original")):], "modified")
	h = &holed{data, map[int64]bool{}}
	if a, err = open(t, h); err != nil {
		t.Fatal(err)
	}
	if _, err := unpack(t, h, a, 0); !errors.Is(err, zip.ErrChecksum) {
		t.Fatalf("got %v, want a checksum error", err)
	}
}

// More files than the classic format counts: zip64.
func TestZip64(t *testing.T) {
	items := make([]item, 70_000)
	for i := range items {
		items[i] = item{zip.FileHeader{Name: fmt.Sprintf("f%05d", i)}, fmt.Appendf(nil, "file %d", i)}
	}
	h := &holed{build(t, items...), map[int64]bool{}}
	a, err := open(t, h)
	if err != nil || len(a.Entries) != len(items) {
		t.Fatal(err)
	}
	if got, err := unpack(t, h, a, 69_999); err != nil || string(got) != "file 69999" {
		t.Fatalf("%q, %v", got, err)
	}
}

func TestFolder(t *testing.T) {
	for in, want := range map[string]string{"box/a.zip": "box/a", "a.tar.zip": "a.tar", ".zip": ".zip files", "plain": "plain files"} {
		if got := Folder(in); got != want {
			t.Errorf("Folder(%q) = %q, want %q", in, got, want)
		}
	}
}

func lockedFiles(t testing.TB) []string {
	fs, _ := filepath.Glob("testdata/locked/*.zip")
	if len(fs) < 7 {
		t.Fatalf("only %d protected test files", len(fs))
	}
	return fs
}

// Archives protected by bsdtar, 7-Zip and Info-ZIP with "fungua-hii".
func TestPassword(t *testing.T) {
	var notes strings.Builder
	for i := range 400 {
		fmt.Fprintf(&notes, "line %d of the notes\n", i+1)
	}
	want := map[string]string{"a.txt": "hello from a locked file\n", "dir/notes.txt": notes.String()}
	for _, p := range lockedFiles(t) {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		h := &holed{data, map[int64]bool{}}
		a, err := open(t, h)
		if err != nil || len(a.Entries) != 2 {
			t.Fatal(p, err)
		}
		all := []int{0, 1}
		for range 3 {
			need, err := a.NeedToCheck(all)
			if err != nil {
				t.Fatal(p, err)
			}
			h.get(need)
		}
		for _, wrong := range []string{"", "fungua-hiI"} {
			if err := a.CheckPassword(all, wrong); !errors.Is(err, ErrPassword) {
				t.Errorf("%s: password %q: %v", p, wrong, err)
			}
		}
		if err := a.CheckPassword(all, "fungua-hii"); err != nil {
			t.Fatal(p, err)
		}
		if need, _ := a.Need(all); len(need) > 0 {
			h.get(need)
		}
		for i, e := range a.Entries {
			var b bytes.Buffer
			if err := a.Unpack(i, "fungua-hii", &b); err != nil || b.String() != want[e.Path] || !e.Locked {
				t.Errorf("%s: %+v: %d bytes, %v", p, e, b.Len(), err)
			}
		}

		// Changed data is noticed, whatever it decrypts to.
		off, _ := a.files[1].DataOffset()
		h.data = slices.Clone(data)
		h.data[off+60] ^= 1
		if err := a.Unpack(1, "fungua-hii", io.Discard); err == nil {
			t.Errorf("%s: unpacked changed data", p)
		}
	}
}

type limited struct{ n int64 }

func (l *limited) Write(p []byte) (int, error) { l.n += int64(len(p)); return len(p), nil }

func FuzzArchive(f *testing.F) {
	f.Add(build(f, item{zip.FileHeader{Name: "a", Method: zip.Deflate}, []byte("hello hello hello")}, item{zip.FileHeader{Name: "../b"}, []byte("x")}))
	f.Add([]byte("PK\x05\x06"))
	for _, p := range lockedFiles(f) {
		b, _ := os.ReadFile(p)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		h := &holed{data, map[int64]bool{}}
		a, err := open(t, h)
		if err != nil {
			return
		}
		for i, e := range a.Entries {
			if i == 50 {
				break
			}
			for range 5 {
				need, err := a.Need([]int{i})
				if err != nil || len(need) == 0 {
					break
				}
				h.get(need)
			}
			var w limited
			err := a.Unpack(i, "fungua-hii", &w)
			if w.n > e.Size || (err == nil && (w.n != e.Size || e.Refused != "")) {
				t.Fatalf("%+v: %d bytes, %v", e, w.n, err)
			}
		}
	})
}
