package plugin

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func mode(t *testing.T, p *Plugin, m string) {
	t.Helper()
	if err := p.Call(context.Background(), "mode", m, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryChecksMethods(t *testing.T) {
	ctx := context.Background()
	r := NewRegistry()
	ok := load(t, []string{"discovery:provide", "auth:check", "manifest:transform", "session:hook:done"}, Limits{})
	if err := r.Add(ctx, ok); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(ctx, ok); err == nil {
		t.Fatal("added twice")
	}
	for _, c := range []string{"storage:backend", "transport:scheme:echo"} {
		p := load(t, []string{c}, Limits{})
		p.Name = c
		err := NewRegistry().Add(ctx, p)
		if err == nil || !strings.Contains(err.Error(), "doesn't implement") {
			t.Errorf("%s: %v", c, err)
		}
	}
	if len(r.With("auth:check", "")) != 1 || len(r.With("transport:scheme", "echo")) != 0 {
		t.Fatal("With")
	}
}

func TestDiscoveryOutput(t *testing.T) {
	ctx := context.Background()
	p := load(t, []string{"discovery:provide"}, Limits{})
	peers, err := Discovery{p}.Peers(ctx)
	if err != nil || len(peers) != 1 || peers[0].Source != "plugin:probe" || len(peers[0].Endpoints) != 2 ||
		peers[0].Endpoints[0].Transport != "lan" || peers[0].Endpoints[1].Transport != "plugin" {
		t.Fatalf("%+v %v", peers, err)
	}
	for _, m := range []string{"bad", "many"} {
		mode(t, p, m)
		_, err := Discovery{p}.Peers(ctx)
		var f *Fault
		if !errors.Is(err, ErrInvalidOutput) || !errors.As(err, &f) {
			t.Errorf("%s: %v", m, err)
		}
	}
}

func TestAuthTransformHook(t *testing.T) {
	ctx := context.Background()
	p := load(t, []string{"auth:check", "manifest:transform", "session:hook:done"}, Limits{})
	if ok, _ := Allow(ctx, []*Plugin{p}, AuthRequest{Where: "server", Device: "abcd"}); !ok {
		t.Fatal("allow")
	}
	mode(t, p, "deny")
	if ok, why := Allow(ctx, []*Plugin{p}, AuthRequest{Where: "transfer", Device: "abcd"}); ok || !strings.Contains(why, "not on the list") {
		t.Fatalf("deny: %v %q", ok, why)
	}
	broken, err := Load(ctx, "tiny", module(1, false), nil, Limits{CacheDir: testCache}, nil) // answers nothing: fails closed
	if err != nil {
		t.Fatal(err)
	}
	defer broken.Close(ctx)
	if ok, _ := Allow(ctx, []*Plugin{broken}, AuthRequest{Where: "server"}); ok {
		t.Fatal("a failing auth plugin allowed")
	}

	mode(t, p, "")
	es := []ManifestEntry{{"a.txt", 1}, {"b.txt", 2}}
	r, err := Transform(ctx, p, es)
	if err != nil || len(r.Keep) != 1 || r.Keep[0] != "a.txt" || r.Meta["tag"] != "first" {
		t.Fatalf("%+v %v", r, err)
	}
	mode(t, p, "add")
	if _, err := Transform(ctx, p, es); !errors.Is(err, ErrInvalidOutput) {
		t.Fatalf("transform adding a file: %v", err)
	}

	reg := NewRegistry()
	if err := reg.Add(ctx, p); err != nil {
		t.Fatal(err)
	}
	Hook(ctx, reg, SessionInfo{Event: "failed", Session: "s1"}) // not subscribed
	if errs := Hook(ctx, reg, SessionInfo{Event: "done", Session: "s2", Bytes: 9}); len(errs) != 0 {
		t.Fatal(errs)
	}
	var got []SessionInfo
	if err := p.Call(ctx, "hooks", nil, &got); err != nil || len(got) != 1 || got[0].Session != "s2" {
		t.Fatalf("hooks: %+v %v", got, err)
	}
}
