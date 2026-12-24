package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
)

// A client looks into a protected ZIP of a waiting transfer, gets the
// password wrong once, takes one file of it, and another one later.
func TestChooseThroughAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	u, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := u.LocalAddr().(*net.UDPAddr).Port
	u.Close()
	b, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true, PeerPort: port})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a, _ := start(t) // the sender has to be receiving, to be asked for more
	go Receive(ctx, a)
	ln, info, err := Listen(DefaultEndpoint(b.StateDir()), false)
	if err != nil {
		t.Fatal(err)
	}
	go Serve(ctx, b, ln, info)
	go Receive(ctx, b)
	var c *Client
	for c == nil {
		c, _ = Connect(ctx, b.StateDir())
		time.Sleep(20 * time.Millisecond)
	}
	connect(t, a, b)
	dest := t.TempDir()
	if _, err := c.SetReceiveSettings(ctx, engine.ReceiveSettings{Dest: dest, AskPaired: true}); err != nil {
		t.Fatal(err)
	}
	locked, err := os.ReadFile("../zipview/testdata/locked/aes256-7z.zip")
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "locked.zip")
	os.WriteFile(src, locked, 0o644)
	si, err := a.Send(ctx, engine.SendRequest{Paths: []string{src}, To: []engine.Target{{Peer: "b", Addr: fmt.Sprintf("lan:127.0.0.1:%d", port)}}})
	if err != nil {
		t.Fatal(err)
	}
	for {
		if rs, err := c.Requests(ctx); err != nil {
			t.Fatal(err)
		} else if len(rs) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	fs, err := c.Files(ctx, si.ID)
	if err != nil || len(fs) != 1 || !fs[0].Zip {
		t.Fatalf("%+v %v", fs, err)
	}
	es, err := c.LookInside(ctx, si.ID, fs[0].Index)
	if err != nil || len(es) != 2 || !es[0].Locked {
		t.Fatalf("%+v %v", es, err)
	}
	take := func(i int, password string) transfer.Choice {
		return transfer.Choice{Zips: []transfer.ZipChoice{{File: fs[0].Index, Entries: []int{es[i].Index}, Password: password}}}
	}
	code := func(err error) int {
		var s *StatusError
		errors.As(err, &s)
		if s == nil {
			return 0
		}
		return s.Code
	}
	if err := c.AnswerChoice(ctx, si.ID, take(0, "wrong")); code(err) != 422 {
		t.Fatalf("wrong password: %v", err)
	}
	if err := c.AnswerChoice(ctx, si.ID, transfer.Choice{Files: []int{99}}); code(err) != 409 {
		t.Fatalf("a file that isn't there: %v", err)
	}
	if err := c.AnswerChoice(ctx, "nope", take(0, "x")); code(err) != 404 {
		t.Fatalf("no such request: %v", err)
	}
	if err := c.AnswerChoice(ctx, si.ID, take(0, "fungua-hii")); err != nil {
		t.Fatal(err)
	}
	if f, _ := a.Wait(ctx, si.ID); f.State != engine.StatePartial {
		t.Fatalf("%+v", f)
	}
	if f, err := c.Wait(ctx, si.ID); err != nil || f.State != engine.StatePartial || !f.CanFetch {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "locked", es[0].Path)); err != nil {
		t.Fatal(err)
	}
	if es, err = c.LookInside(ctx, si.ID, fs[0].Index); err != nil || !es[0].Saved || es[1].Saved {
		t.Fatalf("%+v %v", es, err)
	}
	if _, err := c.Files(ctx, "nope"); code(err) != 404 {
		t.Fatalf("files of no session: %v", err)
	}
	if err := c.FetchMore(ctx, "nope", take(1, "x")); code(err) != 409 {
		t.Fatalf("more of no session: %v", err)
	}
}

// connect pairs a and b, as "b" and "a".
func connect(t *testing.T, a, b *engine.Engine) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	o, _ := b.PairOffer(time.Minute)
	go b.PairAccept(ctx, l, o, "a")
	if _, err := a.PairJoin(ctx, l.Addr().String(), o.Code, "b"); err != nil {
		t.Fatal(err)
	}
}
