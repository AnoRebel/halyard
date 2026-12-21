package daemon

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/transport"
)

func start(t *testing.T) (*engine.Engine, context.CancelFunc) {
	t.Helper()
	e, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	ln, info, err := Listen(DefaultEndpoint(e.StateDir()), false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go Serve(ctx, e, ln, info)
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(filepath.Join(e.StateDir(), InfoFile)); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() { cancel(); e.Close() })
	return e, cancel
}

func TestTokenRequired(t *testing.T) {
	e, _ := start(t)
	c, err := Connect(context.Background(), e.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(e.StateDir(), TokenFile)); fi.Mode().Perm() != 0o600 {
		t.Fatal("token file mode", fi.Mode())
	}
	// Same transport, wrong token: rejected, nothing created.
	bad := &Client{http: c.http, token: "wrong"}
	_, err = bad.Send(context.Background(), engine.SendRequest{Text: "x", To: []engine.Target{{Peer: "p"}}})
	if se, ok := err.(*StatusError); !ok || se.Code != http.StatusUnauthorized {
		t.Fatalf("want 401, got %v", err)
	}
	if s, _ := c.Sessions(context.Background()); len(s) != 0 {
		t.Fatal("unauthenticated request created a session")
	}
}

func TestRemoteBindRefused(t *testing.T) {
	for _, ep := range []string{"tcp:0.0.0.0:0", "tcp:192.168.1.10:0", "tcp:[::]:0"} {
		if _, _, err := Listen(ep, false); err != ErrRemoteBind {
			t.Fatalf("%s: %v", ep, err)
		}
	}
	if ln, _, err := Listen("tcp:127.0.0.1:0", false); err != nil {
		t.Fatal(err)
	} else {
		ln.Close()
	}
}

func TestNotRunning(t *testing.T) {
	if _, err := Connect(context.Background(), t.TempDir()); err != ErrNotRunning {
		t.Fatal(err)
	}
}

func TestRoutesAreServed(t *testing.T) {
	e, _ := start(t)
	c, _ := Connect(context.Background(), e.StateDir())
	for _, r := range Routes {
		method, path, _ := strings.Cut(r, " ")
		path = strings.NewReplacer("{id}", "nosuch", "{name}", "nosuch").Replace(path)
		err := c.do(context.Background(), method, path, nil, nil)
		if se, ok := err.(*StatusError); ok && se.Code == http.StatusNotFound && !strings.Contains(se.Message, "session") && !strings.Contains(se.Message, "peer") && !strings.Contains(se.Message, "drop receive") && !strings.Contains(se.Message, "grant") && !strings.Contains(se.Message, "sync pair") && !strings.Contains(se.Message, "plugin") {
			t.Fatalf("%s not routed", r)
		}
	}
}

// Session events reach a client over GET /v1/events, and the stream ends
// when the daemon stops.
func TestEventsStream(t *testing.T) {
	e, cancel := start(t)
	c, err := Connect(context.Background(), e.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	evs, err := c.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pairWith(t, e, "p")
	// Nothing listens on port 1: the session starts and fails.
	info, err := c.Send(ctx, engine.SendRequest{Text: "x", To: []engine.Target{{Peer: "p", Addr: "127.0.0.1:1"}}})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for ev := range evs {
		if ev.Session != info.ID {
			continue
		}
		kinds = append(kinds, ev.Kind)
		if ev.Kind == events.Failed || ev.Kind == events.Completed {
			break
		}
	}
	if len(kinds) == 0 || kinds[len(kinds)-1] != events.Failed {
		t.Fatalf("events for the session: %v", kinds)
	}
	cancel() // stop the daemon
	select {
	case _, ok := <-evs:
		for ok {
			_, ok = <-evs
		}
	case <-ctx.Done():
		t.Fatal("stream still open after the daemon stopped")
	}
}

// pairWith pairs e with a throwaway engine, saved in e as name.
func pairWith(t *testing.T, e *engine.Engine, name string) {
	t.Helper()
	other, err := engine.New(engine.Config{StateDir: t.TempDir(), FileKeyStore: true})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ln, err := transport.Loopback{}.Listen(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	o, _ := other.PairOffer(time.Minute)
	errc := make(chan error, 1)
	go func() { _, err := other.PairAccept(ctx, ln, o, "e"); errc <- err }()
	if _, err := e.PairJoin(ctx, ln.Addr().String(), o.Code, name); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

func TestCancelThroughAPI(t *testing.T) {
	e, _ := start(t)
	c, err := Connect(context.Background(), e.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	pairWith(t, e, "p")
	info, err := c.Send(ctx, engine.SendRequest{Text: "x", To: []engine.Target{{Peer: "p", Addr: "127.0.0.1:1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Wait(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.Cancel(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if s, _ := c.Sessions(ctx); len(s) != 0 {
		t.Fatalf("still listed: %+v", s)
	}
	var se *StatusError
	if err := c.Cancel(ctx, info.ID); !errors.As(err, &se) || se.Code != 404 {
		t.Fatalf("second cancel: %v", err)
	}
}

func TestAboutListsCapabilities(t *testing.T) {
	e, _ := start(t)
	c, err := Connect(context.Background(), e.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	i, err := c.About(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if i.Version == "" || !slices.Contains(i.Capabilities, "cancel") {
		t.Fatalf("info: %+v", i)
	}
}
