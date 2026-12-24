package transfer

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

func zipOf(t *testing.T, files map[string][]byte, order ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, n := range order {
		f, err := w.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		f.Write(files[n])
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// entry finds name in the ZIP file.
func entry(t *testing.T, in Inside, file int, name string) int {
	t.Helper()
	es, err := in.List(file)
	if err != nil {
		t.Error(err)
		return -1
	}
	i := slices.IndexFunc(es, func(e zipview.Entry) bool { return e.Path == name })
	if i < 0 {
		t.Errorf("no %s in %+v", name, es)
	}
	return i
}

func read(t *testing.T, dest string, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dest, "payload", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTakeFromZip(t *testing.T) {
	inside := map[string][]byte{"one.bin": randBytes(400_000, 3), "sub/note.txt": []byte("take me"), "two.bin": randBytes(400_000, 4), "last.txt": []byte("me too")}
	archive := zipOf(t, inside, "one.bin", "sub/note.txt", "two.bin", "last.txt")
	f := newFixture(t, "e2e", 1, Options{}, map[string][]byte{"photos.zip": archive, "plain.txt": []byte("plain")})
	zi, plain := f.index(t, "photos.zip"), f.index(t, "plain.txt")
	state, dest := t.TempDir(), t.TempDir()

	r := receiver(t, state, dest)
	r.KeepRest = true
	r.Choose = func(_ *manifest.Manifest, in Inside) (Choice, bool) {
		return Choice{Files: []int{plain}, Zips: []ZipChoice{{File: zi, Entries: []int{entry(t, in, zi, "sub/note.txt")}}}}, true
	}
	res, rerr, serr := f.run(t, r, f.recipients[0], 0)
	if rerr != nil || !errors.Is(serr, ErrPartial) || len(res.Problems) > 0 {
		t.Fatalf("%v, %v, %v", rerr, serr, res)
	}
	if !slices.Equal(res.Unpacked, []string{"payload/photos/sub/note.txt"}) || !slices.Equal(res.Left, []int{zi}) {
		t.Fatalf("%+v", res)
	}
	if read(t, dest, "photos/sub/note.txt") != "take me" || read(t, dest, "plain.txt") != "plain" {
		t.Fatal("wrong content")
	}
	// The end of a ZIP file is read in one piece of 65 KB.
	if got, all := f.sentChunks.Load(), int64(f.m.Files[zi].ChunkCount); got > all/4 {
		t.Fatalf("sent %d of the ZIP file's %d chunks for one tiny file", got, all)
	}
	if es, taken, err := journal.LoadList(state, f.m.SessionID, zi); err != nil || len(es) != 4 || !slices.Equal(taken, []int{1}) {
		t.Fatalf("the list is not kept: %v %v %v", es, taken, err)
	}

	// Another one later, and then the rest: nothing is left to take.
	for _, names := range [][]string{{"last.txt"}, {"one.bin", "two.bin"}} {
		r = receiver(t, state, dest)
		r.KeepRest = true
		r.Choose = func(_ *manifest.Manifest, in Inside) (Choice, bool) {
			z := ZipChoice{File: zi}
			for _, n := range names {
				z.Entries = append(z.Entries, entry(t, in, zi, n))
			}
			return Choice{Zips: []ZipChoice{z}}, true
		}
		if res, rerr, serr = f.run(t, r, f.recipients[0], 0); rerr != nil {
			t.Fatal(rerr)
		}
	}
	if serr != nil || !res.Complete {
		t.Fatalf("everything was taken, but it ended with %v, %+v", serr, res)
	}
	for n, want := range inside {
		if read(t, dest, "photos/"+n) != string(want) {
			t.Fatalf("%s differs", n)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "payload", "photos.zip")); !os.IsNotExist(err) {
		t.Fatal("the ZIP file itself was saved")
	}
	if _, err := os.Stat(filepath.Join(dest, journal.PartDir)); !os.IsNotExist(err) {
		t.Fatal("partial data is still there")
	}
}

func TestTakeFromProtectedZip(t *testing.T) {
	locked, err := os.ReadFile("../zipview/testdata/locked/aes256-7z.zip")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, "e2e", 1, Options{}, map[string][]byte{"locked.zip": locked})
	zi := f.index(t, "locked.zip")
	take := func(password string, check bool) (*Result, string, error) {
		dest := t.TempDir()
		r := receiver(t, t.TempDir(), dest)
		r.Choose = func(_ *manifest.Manifest, in Inside) (Choice, bool) {
			z := ZipChoice{File: zi, Entries: []int{entry(t, in, zi, "a.txt")}, Password: "not it"}
			if check {
				if err := in.CheckPassword(z); !errors.Is(err, zipview.ErrPassword) {
					t.Errorf("a wrong password: %v", err)
				}
			}
			z.Password = password
			if err := in.CheckPassword(z); check && err != nil {
				t.Error(err)
			}
			return Choice{Zips: []ZipChoice{z}}, true
		}
		res, rerr, _ := f.run(t, r, f.recipients[0], 0)
		return res, dest, rerr
	}
	res, dest, err := take("fungua-hii", true)
	if err != nil || len(res.Problems) > 0 || read(t, dest, "locked/a.txt") != "hello from a locked file\n" {
		t.Fatalf("%+v, %v", res, err)
	}
	// Unchecked, a wrong one leaves the file out and says so.
	res, dest, err = take("wrong", false)
	if err != nil || len(res.Problems) != 1 || !strings.Contains(res.Problems[0], "password") || res.Complete {
		t.Fatalf("%+v, %v", res, err)
	}
	if ents, _ := os.ReadDir(dest); len(ents) != 0 {
		t.Fatalf("left behind: %v", ents)
	}
}

func TestDeclineAfterALook(t *testing.T) {
	f := newFixture(t, "e2e", 1, Options{}, map[string][]byte{"a.zip": zipOf(t, nil, "x.txt")})
	state, dest := t.TempDir(), t.TempDir()
	r := receiver(t, state, dest)
	r.Choose = func(_ *manifest.Manifest, in Inside) (Choice, bool) {
		entry(t, in, f.index(t, "a.zip"), "x.txt")
		return Choice{}, false
	}
	if _, rerr, serr := f.run(t, r, f.recipients[0], 0); !errors.Is(rerr, ErrDeclined) || !errors.Is(serr, ErrDeclined) {
		t.Fatal(rerr, serr)
	}
	ents, _ := os.ReadDir(dest)
	if ids, _ := journal.List(state); len(ents) != 0 || len(ids) != 0 {
		t.Fatalf("left behind: %v, %v", ents, ids)
	}
}

// One damaged file in a ZIP file doesn't keep the others out, and what isn't
// a ZIP file says so.
func TestDamagedZip(t *testing.T) {
	data := zipOf(t, map[string][]byte{"bad.txt": []byte("original"), "good.txt": []byte("good")}, "bad.txt", "good.txt")
	copy(data[bytes.Index(data, []byte("original")):], "modified")
	f := newFixture(t, "e2e", 1, Options{}, map[string][]byte{"a.zip": data, "no.zip": randBytes(90_000, 9)})
	dest := t.TempDir()
	r := receiver(t, t.TempDir(), dest)
	r.Choose = func(_ *manifest.Manifest, in Inside) (Choice, bool) {
		if _, err := in.List(f.index(t, "no.zip")); !errors.Is(err, zipview.ErrDamaged) {
			t.Errorf("no.zip: %v", err)
		}
		return Choice{Zips: []ZipChoice{{File: f.index(t, "a.zip"), Entries: []int{0, 1}}}}, true
	}
	res, rerr, _ := f.run(t, r, f.recipients[0], 0)
	if rerr != nil || len(res.Problems) != 1 || !strings.Contains(res.Problems[0], "bad.txt") || read(t, dest, "a/good.txt") != "good" {
		t.Fatalf("%+v, %v", res, rerr)
	}
	if ents, _ := os.ReadDir(filepath.Join(dest, "payload", "a")); len(ents) != 1 {
		t.Fatalf("saved %v", ents)
	}
}

// Interrupted while the chosen files arrive, it goes on without another look.
func TestZipChoiceSurvivesInterruption(t *testing.T) {
	big := randBytes(300_000, 5)
	f := newFixture(t, "e2e", 1, Options{}, map[string][]byte{"a.zip": zipOf(t, map[string][]byte{"big.bin": big, "x": randBytes(200_000, 6)}, "x", "big.bin")})
	zi := f.index(t, "a.zip")
	state, dest := t.TempDir(), t.TempDir()
	r := receiver(t, state, dest)
	r.CheckpointEvery = 1
	r.Choose = func(*manifest.Manifest, Inside) (Choice, bool) {
		return Choice{Zips: []ZipChoice{{File: zi, Entries: []int{1}}}}, true
	}
	if _, err, _ := f.run(t, r, f.recipients[0], 200_000); err == nil {
		t.Fatal("expected the cut connection to fail")
	}
	if s, err := journal.Load(state, f.m.SessionID); err != nil || s.Partial || s.Bytes == 0 {
		t.Fatalf("%+v, %v", s, err)
	}
	f.sentChunks.Store(0)
	res, rerr, _ := f.run(t, receiver(t, state, dest), f.recipients[0], 0)
	if rerr != nil || len(res.Unpacked) != 1 || read(t, dest, "a/big.bin") != string(big) {
		t.Fatalf("%+v, %v", res, rerr)
	}
	if n := f.sentChunks.Load(); n > int64(f.m.Files[zi].ChunkCount)/2 {
		t.Fatalf("sent %d of %d chunks again", n, f.m.Files[zi].ChunkCount)
	}
}
