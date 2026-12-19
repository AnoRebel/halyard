package daemon

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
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
		path = strings.ReplaceAll(path, "{id}", "nosuch")
		err := c.do(context.Background(), method, path, nil, nil)
		if se, ok := err.(*StatusError); ok && se.Code == http.StatusNotFound && !strings.Contains(se.Message, "session") {
			t.Fatalf("%s not routed", r)
		}
	}
}
