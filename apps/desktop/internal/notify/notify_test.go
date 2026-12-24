package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
)

func peer(name, state string) engine.PeerState {
	return engine.PeerState{ID: "id-" + name, Name: name, State: state}
}

func TestDecide(t *testing.T) {
	done := events.Event{Kind: events.Completed}
	cases := []struct {
		name  string
		ev    events.Event
		s     engine.SessionInfo
		title string // "" = no notification
		body  string
	}{
		{"progress is quiet", events.Event{Kind: events.Progress},
			engine.SessionInfo{State: engine.StateRunning}, "", ""},
		{"user pause is quiet", events.Event{Kind: events.Paused},
			engine.SessionInfo{State: engine.StatePaused, Direction: "send"}, "", ""},
		{"first of two recipients done", done,
			engine.SessionInfo{State: engine.StateRunning, Direction: "send", Peers: []engine.PeerState{peer("laptop", "completed"), peer("phone", "running")}}, "", ""},
		{"sent to all", done,
			engine.SessionInfo{State: engine.StateCompleted, Direction: "send", TotalBytes: 2048, Peers: []engine.PeerState{peer("laptop", "completed"), peer("phone", "completed")}},
			"Sent to laptop and phone", "2.0 KB"},
		{"text sent", done,
			engine.SessionInfo{State: engine.StateCompleted, Direction: "send", Text: &manifest.InlineText{Data: "meet at 6\nbring the charts"}, Peers: []engine.PeerState{peer("laptop", "completed")}},
			"Sent to laptop", "meet at 6"},
		{"partly failed", events.Event{Kind: events.Failed},
			engine.SessionInfo{State: engine.StateFailed, Direction: "send", Error: "some recipients did not finish",
				Peers: []engine.PeerState{peer("laptop", "completed"), peer("phone", "failed")}},
			"Not delivered to phone", "It can be resumed."},
		{"declined", events.Event{Kind: events.Declined},
			engine.SessionInfo{State: engine.StateDeclined, Direction: "send", Peers: []engine.PeerState{peer("laptop", "declined")}},
			"laptop declined the transfer", ""},
		{"declining here is quiet", events.Event{Kind: events.Declined},
			engine.SessionInfo{State: engine.StateDeclined, Direction: "receive", Peers: []engine.PeerState{peer("desk", "declined")}}, "", ""},
		{"received a file", done,
			engine.SessionInfo{State: engine.StateCompleted, Direction: "receive", TotalBytes: 1 << 20, Paths: []string{"/home/u/Downloads/report.pdf"}, Peers: []engine.PeerState{peer("desk", "completed")}},
			"Received from desk", "report.pdf (1.0 MB)"},
		{"received text", done,
			engine.SessionInfo{State: engine.StateCompleted, Direction: "receive", Text: &manifest.InlineText{Data: "hello\nworld"}, Peers: []engine.PeerState{peer("desk", "completed")}},
			"Received from desk", "hello"},
		{"asked first", events.Event{Kind: events.Requested},
			engine.SessionInfo{ID: "s", State: engine.StateAsking, Direction: "receive", TotalBytes: 3 << 20, Peers: []engine.PeerState{peer("desk", "asking")}},
			"desk wants to send you 3.1 MB", "Open Halyard to accept or decline."},
		{"received some files", events.Event{Kind: events.Partial},
			engine.SessionInfo{State: engine.StatePartial, Direction: "receive", TotalBytes: 6, Paths: []string{"/d/b.txt"}, Peers: []engine.PeerState{peer("desk", "partial")}},
			"Received from desk", "b.txt (6 B)"},
		{"sent some files", events.Event{Kind: events.Partial},
			engine.SessionInfo{State: engine.StatePartial, Direction: "send", Peers: []engine.PeerState{peer("desk", "partial")}},
			"Sent to desk", "Some files were left out."},
		{"answered before the notice", events.Event{Kind: events.Requested},
			engine.SessionInfo{State: engine.StateRunning, Direction: "receive", Peers: []engine.PeerState{peer("desk", "running")}}, "", ""},
		{"receive failed", events.Event{Kind: events.Failed},
			engine.SessionInfo{State: engine.StateFailed, Direction: "receive", Peers: []engine.PeerState{{ID: "abcdefghijkl", State: "failed"}}},
			"Receiving from abcdefgh stopped", "Open Halyard to see why."},
	}
	for _, c := range cases {
		n, ok := Decide(c.ev, c.s)
		if c.title == "" {
			if ok {
				t.Errorf("%s: notified %+v", c.name, n)
			}
			continue
		}
		if !ok || n.Title != c.title || (c.body != "" && n.Body != c.body) {
			t.Errorf("%s: got %+v %v, want %q / %q", c.name, n, ok, c.title, c.body)
		}
	}
}

// Choosing is offered only where there is something to choose.
func TestRequestActions(t *testing.T) {
	for _, c := range []struct {
		s    engine.SessionInfo
		want string
	}{
		{engine.SessionInfo{Files: 1, Names: []string{"a.pdf"}}, "accept decline"},
		{engine.SessionInfo{Files: 1, Names: []string{"Photos.ZIP"}}, "accept choose decline"},
		{engine.SessionInfo{Files: 9, Names: []string{"trip"}}, "accept choose decline"},
		{engine.SessionInfo{Text: &manifest.InlineText{Data: "x"}}, "accept decline"},
	} {
		c.s.State = engine.StateAsking
		n, _ := Decide(events.Event{Kind: events.Requested}, c.s)
		var got []string
		for _, a := range n.Actions {
			got = append(got, a.Do)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%v: %v, want %s", c.s.Names, got, c.want)
		}
	}
}

func TestQuiet(t *testing.T) {
	var q Quiet
	now := time.Now()
	if off, _ := q.Silenced(now); off {
		t.Fatal("silenced by default")
	}
	q.Until(now.Add(time.Hour))
	if off, until := q.Silenced(now.Add(59 * time.Minute)); !off || !until.Equal(now.Add(time.Hour)) {
		t.Fatal("not silenced within the hour")
	}
	if off, _ := q.Silenced(now.Add(61 * time.Minute)); off {
		t.Fatal("still silenced after the hour")
	}
	q.Until(time.Time{})
	if off, _ := q.Silenced(now); off {
		t.Fatal("turning it back on didn't")
	}
}

type fakeSource struct {
	evs      []events.Event
	sessions map[string]engine.SessionInfo
}

func (f *fakeSource) Events(ctx context.Context) (<-chan events.Event, error) {
	ch := make(chan events.Event, len(f.evs))
	for _, e := range f.evs {
		ch <- e
	}
	close(ch)
	f.evs = nil // the next reconnect streams nothing
	return ch, nil
}

func (f *fakeSource) Session(_ context.Context, id string) (engine.SessionInfo, error) {
	return f.sessions[id], nil
}

// Run notifies once per session outcome and honours Do not disturb.
func TestRun(t *testing.T) {
	sent := engine.SessionInfo{ID: "s1", State: engine.StateCompleted, Direction: "send", Peers: []engine.PeerState{peer("a", "completed"), peer("b", "completed")}}
	quiet := engine.SessionInfo{ID: "s2", State: engine.StateCompleted, Direction: "send", Peers: []engine.PeerState{peer("c", "completed")}}
	src := &fakeSource{
		evs: []events.Event{
			{Kind: events.Completed, Session: "s1", Peer: "id-a"},
			{Kind: events.Completed, Session: "s1", Peer: "id-b"}, // same outcome: once
		},
		sessions: map[string]engine.SessionInfo{"s1": sent, "s2": quiet},
	}
	var q Quiet
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var got []Notice
	Run(ctx, src, &q, func(n Notice) { got = append(got, n) })
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Sent to a and b") {
		t.Fatalf("notices: %+v", got)
	}

	q.Until(time.Now().Add(time.Hour))
	src.evs = []events.Event{{Kind: events.Completed, Session: "s2", Peer: "id-c"}}
	got = nil
	ctx2, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	Run(ctx2, src, &q, func(n Notice) { got = append(got, n) })
	if len(got) != 0 {
		t.Fatalf("notified during Do not disturb: %+v", got)
	}
}
