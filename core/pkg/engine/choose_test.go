package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/journal"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

// chooseBed is two paired, receiving devices; b asks before it receives.
type chooseBed struct {
	*testing.T
	ctx  context.Context
	a, b *Engine
	addr string
	dest string
}

func newChooseBed(t *testing.T) *chooseBed {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	t.Cleanup(cancel)
	c := &chooseBed{T: t, ctx: ctx, a: newEngine(t), b: newEngine(t), dest: t.TempDir()}
	pair(t, c.a, c.b)
	if err := c.b.SetReceiveSettings(ReceiveSettings{Dest: c.dest, AskPaired: true}); err != nil {
		t.Fatal(err)
	}
	bl, err := c.b.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	c.addr = bl.Addr().String()
	go c.b.Receive(ctx, bl, ReceiveOptions{UseSettings: true})
	al, err := c.a.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	go c.a.Receive(ctx, al, ReceiveOptions{Dest: t.TempDir()})
	p, _ := c.b.peers.Find("a")
	p.Addrs = []string{al.Addr().String()}
	if err := c.b.peers.Put(p); err != nil {
		t.Fatal(err)
	}
	return c
}

// send sends box/{one,two,three}.txt and waits for b's question.
func (c *chooseBed) send() string {
	c.Helper()
	files := map[string][]byte{}
	for _, n := range []string{"one", "two", "three"} {
		files[n+".txt"] = []byte("content of " + n)
	}
	return c.sendFiles(files)
}

func (c *chooseBed) sendFiles(files map[string][]byte) string {
	c.Helper()
	box := filepath.Join(c.TempDir(), "box")
	os.Mkdir(box, 0o755)
	for n, b := range files {
		os.WriteFile(filepath.Join(box, n), b, 0o644)
	}
	i, err := c.a.Send(c.ctx, SendRequest{Paths: []string{box}, To: []Target{{Peer: "b", Addr: c.addr}}})
	if err != nil {
		c.Fatal(err)
	}
	c.until("b asks", func() bool { return len(c.b.Requests()) == 1 })
	return i.ID
}

func (c *chooseBed) until(what string, ok func() bool) {
	c.Helper()
	for !ok() {
		select {
		case <-c.ctx.Done():
			c.Fatalf("%s: never", what)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (c *chooseBed) state(e *Engine, sid string) SessionInfo {
	for _, i := range e.Sessions() {
		if i.ID == sid {
			return i
		}
	}
	return SessionInfo{}
}

func (c *chooseBed) file(sid, path string) int {
	c.Helper()
	fs, err := c.b.Files(sid)
	if err != nil {
		c.Fatal(err)
	}
	for _, f := range fs {
		if f.Path == "box/"+path {
			return f.Index
		}
	}
	c.Fatalf("no %s in %+v", path, fs)
	return 0
}

func (c *chooseBed) saved(names ...string) {
	c.Helper()
	ents, _ := os.ReadDir(filepath.Join(c.dest, "box"))
	if len(ents) != len(names) {
		c.Fatalf("saved %v, want %v", ents, names)
	}
	for _, n := range names {
		if b, err := os.ReadFile(filepath.Join(c.dest, "box", n+".txt")); err != nil || string(b) != "content of "+n {
			c.Fatalf("%s: %q, %v", n, b, err)
		}
	}
}

func TestChooseFilesAndFetchTheRest(t *testing.T) {
	c := newChooseBed(t)
	sid := c.send()
	if err := c.b.AnswerChoice(c.ctx, sid, transfer.Choice{}); err == nil {
		t.Fatal("accepted an empty choice")
	}
	if err := c.b.AnswerChoice(c.ctx, sid, transfer.Choice{Files: []int{77}}); err == nil {
		t.Fatal("accepted a file the transfer doesn't have")
	}
	if err := c.b.AnswerChoice(c.ctx, sid, transfer.Choice{Files: []int{c.file(sid, "two.txt")}}); err != nil {
		t.Fatal(err)
	}
	c.until("both partial", func() bool {
		return c.state(c.a, sid).State == StatePartial && c.state(c.b, sid).State == StatePartial
	})
	if i := c.state(c.b, sid); i.Left != 2 || !i.CanFetch || i.TotalBytes != int64(len("content of two")) || len(i.Paths) != 1 {
		t.Fatalf("%+v", i)
	}
	c.saved("two")

	// It comes without another question, and only once.
	if err := c.b.FetchMore(c.ctx, sid, transfer.Choice{Files: []int{c.file(sid, "one.txt")}}); err != nil {
		t.Fatal(err)
	}
	c.until("one more file", func() bool { return c.state(c.b, sid).Left == 1 && c.state(c.a, sid).State == StatePartial })
	c.saved("one", "two")
	if err := c.b.FetchMore(c.ctx, sid, transfer.Choice{Files: []int{c.file(sid, "three.txt")}}); err != nil {
		t.Fatal(err)
	}
	c.until("both complete", func() bool {
		return c.state(c.a, sid).State == StateCompleted && c.state(c.b, sid).State == StateCompleted
	})
	c.saved("one", "two", "three")
	if _, err := os.Stat(transfer.OutboxFile(c.a.cfg.StateDir, sid, "")); !os.IsNotExist(err) {
		t.Fatal("the sender still keeps a transfer that is done")
	}
	if err := c.b.FetchMore(c.ctx, sid, transfer.Choice{Files: []int{0}}); !errors.Is(err, ErrNotKept) {
		t.Fatalf("got %v, want ErrNotKept", err)
	}
}

func TestRestIsRefused(t *testing.T) {
	c := newChooseBed(t)
	partial := func() (string, transfer.Choice) {
		sid := c.send()
		rest := transfer.Choice{Files: []int{c.file(sid, "three.txt")}}
		if err := c.b.AnswerChoice(c.ctx, sid, transfer.Choice{Files: []int{c.file(sid, "one.txt")}}); err != nil {
			t.Fatal(err)
		}
		c.until("partial", func() bool {
			return c.state(c.a, sid).State == StatePartial && c.state(c.b, sid).State == StatePartial
		})
		return sid, rest
	}
	refused := func(what, sid string, rest transfer.Choice) {
		t.Helper()
		if err := c.b.FetchMore(c.ctx, sid, rest); !errors.Is(err, ErrNotKept) {
			t.Fatalf("%s: got %v, want ErrNotKept", what, err)
		}
		if i := c.state(c.b, sid); i.State != StatePartial {
			t.Fatalf("%s: the transfer is %s afterwards", what, i.State)
		}
	}

	sid, rest := partial()
	if err := c.a.Forget(sid); err != nil {
		t.Fatal(err)
	}
	refused("removed by the sender", sid, rest)

	sid, rest = partial()
	targets, _ := c.a.loadTargets(sid)
	for id, x := range targets {
		x.Partial = time.Now().Add(-keepPartial - time.Hour)
		targets[id] = x
	}
	if err := c.a.saveTargets(sid, targets); err != nil {
		t.Fatal(err)
	}
	refused("after 7 days", sid, rest)

	// Another paired device that knows the ID gets nothing.
	sid, rest = partial()
	x := newEngine(t)
	pair(t, x, c.a)
	p, _ := x.peers.Find("b") // pair names the second device so
	bp, _ := c.b.peers.Find("a")
	p.Addrs = bp.Addrs
	x.peers.Put(p)
	if err := x.askRest(c.ctx, p.ID, sid); !errors.Is(err, ErrNotKept) {
		t.Fatalf("another device: got %v", err)
	}
	if i := c.state(c.a, sid); i.State != StatePartial {
		t.Fatalf("the sender's transfer is %s", i.State)
	}

	// The receiver removes it: the file stays, what is kept goes.
	if err := c.b.Forget(sid); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Load(c.b.cfg.StateDir, sid); err == nil {
		t.Fatal("the removed transfer is still kept")
	}
	if err := c.b.FetchMore(c.ctx, sid, rest); !errors.Is(err, ErrNotKept) {
		t.Fatalf("got %v", err)
	}
}

// After a restart both devices still list it, until it expires.
func TestPartialAfterRestart(t *testing.T) {
	c := newChooseBed(t)
	sid := c.send()
	c.b.AnswerChoice(c.ctx, sid, transfer.Choice{Files: []int{c.file(sid, "one.txt")}})
	c.until("partial", func() bool {
		return c.state(c.a, sid).State == StatePartial && c.state(c.b, sid).State == StatePartial
	})
	for _, e := range []*Engine{c.a, c.b} {
		e.mu.Lock()
		delete(e.sessions, sid) // as after a restart: only the disk knows
		e.mu.Unlock()
		if i := c.state(e, sid); i.State != StatePartial {
			b, _ := json.Marshal(i)
			t.Fatalf("listed as %s", b)
		}
	}
	if i := c.state(c.b, sid); i.Left != 2 || !i.CanFetch {
		t.Fatalf("%+v", i)
	}
	if _, err := c.a.Resume(c.ctx, sid); err == nil {
		t.Fatal("resumed a transfer that is done")
	}
	old := time.Now().Add(-keepPartial - time.Hour)
	os.Chtimes(filepath.Join(c.b.cfg.StateDir, "sessions", sid, "meta.json"), old, old)
	if i := c.state(c.b, sid); i.ID != "" {
		t.Fatalf("still listed after 7 days: %+v", i)
	}
}

func TestLookIntoZip(t *testing.T) {
	locked, err := os.ReadFile("../zipview/testdata/locked/zipcrypto-infozip.zip")
	if err != nil {
		t.Fatal(err)
	}
	c := newChooseBed(t)
	sid := c.sendFiles(map[string][]byte{"locked.zip": locked, "one.txt": []byte("content of one")})
	zi, one := c.file(sid, "locked.zip"), c.file(sid, "one.txt")
	es, err := c.b.LookInside(c.ctx, sid, zi)
	if err != nil || len(es) != 2 || es[0].Path != "a.txt" || !es[0].Locked {
		t.Fatalf("%+v, %v", es, err)
	}
	if _, err := c.b.LookInside(c.ctx, sid, one); !errors.Is(err, zipview.ErrDamaged) {
		t.Fatalf("looked into a text file: %v", err)
	}
	take := func(entry int, password string) transfer.Choice {
		return transfer.Choice{Zips: []transfer.ZipChoice{{File: zi, Entries: []int{entry}, Password: password}}}
	}
	if err := c.b.AnswerChoice(c.ctx, sid, take(0, "wrong")); !errors.Is(err, zipview.ErrPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := c.b.AnswerChoice(c.ctx, sid, take(9, "fungua-hii")); err == nil {
		t.Fatal("took a file the ZIP doesn't have")
	}
	if len(c.b.Requests()) != 1 {
		t.Fatal("no longer asking")
	}
	if err := c.b.AnswerChoice(c.ctx, sid, take(0, "fungua-hii")); err != nil {
		t.Fatal(err)
	}
	partial := func() bool {
		return c.state(c.a, sid).State == StatePartial && c.state(c.b, sid).State == StatePartial
	}
	c.until("partial", partial)
	if i := c.state(c.b, sid); i.Error != "" || len(i.Paths) != 1 || i.Paths[0] != "box/locked/a.txt" {
		t.Fatalf("%+v", i)
	}
	if b, _ := os.ReadFile(filepath.Join(c.dest, "box", "locked", "a.txt")); string(b) != "hello from a locked file\n" {
		t.Fatalf("%q", b)
	}
	for _, dir := range []string{c.a.cfg.StateDir, c.b.cfg.StateDir} { // the password stays in memory
		filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "fungua-hii") {
				t.Errorf("the password is in %s", p)
			}
			return nil
		})
	}

	// Later: the list is still known, a wrong password is reported and the
	// right one works.
	if es, err = c.b.LookInside(c.ctx, sid, zi); err != nil || !es[0].Saved || es[1].Saved {
		t.Fatalf("%+v, %v", es, err)
	}
	if err := c.b.FetchMore(c.ctx, sid, take(1, "wrong")); err != nil {
		t.Fatal(err)
	}
	c.until("the wrong password shows", func() bool { return partial() && strings.Contains(c.state(c.b, sid).Error, "password") })
	if err := c.b.FetchMore(c.ctx, sid, take(1, "fungua-hii")); err != nil {
		t.Fatal(err)
	}
	c.until("the other one", func() bool {
		_, err := os.Stat(filepath.Join(c.dest, "box", "locked", "dir", "notes.txt"))
		return err == nil && partial()
	})
	if err := c.b.FetchMore(c.ctx, sid, transfer.Choice{Files: []int{one}}); err != nil {
		t.Fatal(err)
	}
	c.until("complete", func() bool {
		return c.state(c.a, sid).State == StateCompleted && c.state(c.b, sid).State == StateCompleted
	})
}

// A ZIP nobody looked into while asked can still be looked into later.
func TestLookIntoZipLater(t *testing.T) {
	locked, _ := os.ReadFile("../zipview/testdata/locked/aes256-7z.zip")
	c := newChooseBed(t)
	sid := c.sendFiles(map[string][]byte{"locked.zip": locked, "one.txt": []byte("content of one")})
	zi := c.file(sid, "locked.zip")
	c.b.AnswerChoice(c.ctx, sid, transfer.Choice{Files: []int{c.file(sid, "one.txt")}})
	partial := func() bool {
		return c.state(c.a, sid).State == StatePartial && c.state(c.b, sid).State == StatePartial
	}
	c.until("partial", partial)
	if es, err := c.b.LookInside(c.ctx, sid, zi); err != nil || len(es) != 2 {
		t.Fatalf("%+v, %v", es, err)
	}
	c.until("partial again", partial)
	c.saved("one")
}

// A look isn't an answer: the user is asked again if the sender comes back.
func TestLookIsNotAcceptance(t *testing.T) {
	locked, _ := os.ReadFile("../zipview/testdata/locked/aes256-7z.zip")
	c := newChooseBed(t)
	sid := c.sendFiles(map[string][]byte{"locked.zip": locked})
	if _, err := c.b.LookInside(c.ctx, sid, c.file(sid, "locked.zip")); err != nil {
		t.Fatal(err)
	}
	if err := c.a.Pause(sid); err != nil {
		t.Fatal(err)
	}
	if _, err := c.a.Resume(c.ctx, sid); err != nil {
		t.Fatal(err)
	}
	first := time.Now()
	c.until("asked again", func() bool {
		r := c.b.Requests()
		return len(r) == 1 && r[0].Time.After(first)
	})
	if err := c.b.Answer(sid, false); err != nil {
		t.Fatal(err)
	}
	c.until("declined", func() bool { return c.state(c.a, sid).State == StateDeclined })
	c.until("nothing left behind", func() bool { ents, _ := os.ReadDir(c.dest); return len(ents) == 0 })
}

// Both sides may rename: the sender what it picks, the receiver anything in
// the transfer, in ZIP files too. New names stay for files fetched later,
// after a restart as well.
func TestRename(t *testing.T) {
	zip, err := os.ReadFile("../zipview/testdata/locked/zipcrypto-infozip.zip")
	if err != nil {
		t.Fatal(err)
	}
	c := newChooseBed(t)
	box := filepath.Join(t.TempDir(), "IMG_box")
	os.MkdirAll(filepath.Join(box, "in"), 0o755)
	os.WriteFile(filepath.Join(box, "one.txt"), []byte("one"), 0o644)
	os.WriteFile(filepath.Join(box, "in", "two.txt"), []byte("two"), 0o644)
	os.WriteFile(filepath.Join(box, "in", "three.txt"), []byte("three"), 0o644)
	os.WriteFile(filepath.Join(box, "z.zip"), zip, 0o644)
	send := func(name string) (SessionInfo, error) {
		return c.a.Send(c.ctx, SendRequest{Paths: []string{box}, Names: map[string]string{box: name}, To: []Target{{Peer: "b", Addr: c.addr}}})
	}
	if _, err := send("../up"); err == nil {
		t.Fatal("sent under an unsafe name")
	}
	i, err := send("box")
	if err != nil || i.Names[0] != "box" {
		t.Fatalf("%+v, %v", i, err)
	}
	sid := i.ID
	c.until("b asks", func() bool { return len(c.b.Requests()) == 1 })
	one, two, three, z := c.file(sid, "one.txt"), c.file(sid, "in/two.txt"), c.file(sid, "in/three.txt"), c.file(sid, "z.zip")
	for _, bad := range []manifest.Names{{"box": ".."}, {"box/one.txt": "a/b"}, {"box/in/two.txt": "three.txt"}, {"box/one.txt": "IN"}} {
		if c.b.AnswerChoice(c.ctx, sid, transfer.Choice{Files: []int{one}, Names: bad}) == nil {
			t.Fatalf("took %v", bad)
		}
	}
	err = c.b.AnswerChoice(c.ctx, sid, transfer.Choice{Files: []int{one, two},
		Zips:  []transfer.ZipChoice{{File: z, Entries: []int{0}, Password: "fungua-hii"}},
		Names: manifest.Names{"box": "Trip", "box/one.txt": "first.txt", "box/in": "days", "box/z.zip": "papers.zip", "box/z.zip/a.txt": "letter.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	c.until("partial", func() bool {
		return c.state(c.a, sid).State == StatePartial && c.state(c.b, sid).State == StatePartial
	})
	has := func(p, want string) {
		t.Helper()
		if b, err := os.ReadFile(filepath.Join(c.dest, p)); err != nil || string(b) != want {
			t.Errorf("%s: %q, %v", p, b, err)
		}
	}
	has("Trip/first.txt", "one")
	has("Trip/days/two.txt", "two")
	has("Trip/papers/letter.txt", "hello from a locked file\n")
	if s := c.state(c.b, sid); s.Names[0] != "Trip" || s.Error != "" {
		t.Errorf("%+v", s)
	}
	s, err := journal.Load(c.b.StateDir(), sid) // what a restart reads
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range sessionFiles(s.Manifest, s.Names, func(int) bool { return true }) {
		if f.Index == three && f.SaveAs != "Trip/days/three.txt" {
			t.Errorf("%+v", f)
		}
	}
	if err := c.b.FetchMore(c.ctx, sid, transfer.Choice{Files: []int{three}, Names: manifest.Names{"box/in/three.txt": "3.txt"}}); err != nil {
		t.Fatal(err)
	}
	c.until("the third", func() bool { _, err := os.Stat(filepath.Join(c.dest, "Trip/days/3.txt")); return err == nil })
	has("Trip/days/3.txt", "three")
	if _, err := os.Stat(filepath.Join(c.dest, "box")); err == nil {
		t.Error("the old folder is there, too")
	}
}
