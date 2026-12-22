package engine

import (
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/events"
)

func TestRate(t *testing.T) {
	t0 := time.Unix(1_000_000, 0)
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
	var r rate
	r.add(at(0), 1000) // resumed with 1000 bytes already done
	r.add(at(1), 2000)
	if _, _, ok := r.speeds(at(1)); ok {
		t.Fatal("speed before the warm-up")
	}
	for s := 2; s <= 10; s++ {
		r.add(at(float64(s)), 1000+int64(s)*1000) // 1000 B/s
	}
	roll, avg, ok := r.speeds(at(10))
	if !ok || roll != 1000 || avg != 1000 {
		t.Fatalf("steady: %v %v %v", roll, avg, ok)
	}
	// Speed triples: the rolling figure follows within the window, the
	// average lags.
	for s := 11; s <= 15; s++ {
		r.add(at(float64(s)), 11000+int64(s-10)*3000)
	}
	roll, avg, _ = r.speeds(at(15))
	if roll != 3000 || avg <= 1000 || avg >= 3000 {
		t.Fatalf("after speed-up: rolling %v average %v", roll, avg)
	}
	// Stalled: rolling falls as time passes without data.
	if roll, _, _ = r.speeds(at(20)); roll >= 3000 {
		t.Fatalf("stalled: %v", roll)
	}
	r.reset()
	if _, _, ok := r.speeds(at(20)); ok {
		t.Fatal("speed right after a reset")
	}
	if eta(3000, 1000) != 3 || eta(3001, 1000) != 4 || eta(0, 1000) != 0 || eta(10, 0) != 0 {
		t.Fatal("eta")
	}
}

// track adds speed and ETA to the events it passes on and to the session,
// using each event's own time (a fake clock here).
func TestTrackSpeed(t *testing.T) {
	e := newEngine(t)
	s, err := e.register(SessionInfo{ID: "s1", Direction: "send", State: StateRunning, TotalBytes: 100_000,
		Peers: []PeerState{{ID: "p", State: StateRunning}}}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	info := func() SessionInfo {
		e.mu.Lock()
		defer e.mu.Unlock()
		return s.info
	}
	ch, stop := e.Events(64)
	defer stop()
	t0 := time.Unix(1_000_000, 0)
	emit := func(sec int, kind string, bytes int64) events.Event {
		e.raw.Emit(events.Event{Time: t0.Add(time.Duration(sec) * time.Second), Kind: kind, Session: "s1",
			Direction: "send", Peer: "p", Bytes: bytes, TotalBytes: 100_000})
		select {
		case ev := <-ch:
			return ev
		case <-time.After(5 * time.Second):
			t.Fatal("no event passed on")
		}
		return events.Event{}
	}
	if ev := emit(0, events.Progress, 0); ev.BytesPerSecond != 0 || ev.ETASeconds != 0 {
		t.Fatalf("speed at the start: %+v", ev)
	}
	emit(1, events.Progress, 10_000)
	if ev := emit(1, events.Progress, 10_000); ev.ETASeconds != 0 {
		t.Fatalf("ETA before 2 s of data: %+v", ev)
	}
	ev := emit(4, events.Progress, 40_000) // 10 kB/s, 60 kB left
	if ev.BytesPerSecond != 10_000 || ev.AverageBytesPerSecond != 10_000 || ev.ETASeconds != 6 {
		t.Fatalf("running: %+v", ev)
	}
	if i := info(); i.BytesPerSecond != 10_000 || i.ETASeconds != 6 || i.Peers[0].ETASeconds != 6 {
		t.Fatalf("session: %+v", i)
	}
	if ev := emit(5, events.Paused, 45_000); ev.BytesPerSecond != 0 || ev.ETASeconds != 0 {
		t.Fatalf("paused: %+v", ev)
	}
	if i := info(); i.BytesPerSecond != 0 || i.ETASeconds != 0 {
		t.Fatalf("paused session: %+v", i)
	}
	// Resumed, then done: the speed goes, the average over the run stays.
	e.setPeerState(s, "p", StateRunning, nil)
	emit(10, events.Progress, 45_000)
	if ev := emit(12, events.Completed, 100_000); ev.BytesPerSecond != 0 || ev.ETASeconds != 0 || ev.AverageBytesPerSecond != 27_500 {
		t.Fatalf("completed: %+v", ev)
	}
}

// A transfer's events update its session as they're emitted: the moment
// the completing Emit returns, the session has its average speed. (Tracked
// on a goroutine, a fast transfer could finish and be reported before its
// events were seen, with no speed.)
func TestTrackedOnEmit(t *testing.T) {
	e := &Engine{sessions: map[string]*session{}}
	e.raw.Handle = e.track
	e.sessions["s"] = &session{info: SessionInfo{ID: "s", TotalBytes: 300}}
	t0 := time.Now()
	for i, k := range []string{events.Started, events.Progress, events.Progress, events.Completed} {
		e.raw.Emit(events.Event{Kind: k, Session: "s", Peer: "p", Bytes: int64(i * 100), Time: t0.Add(time.Duration(i) * 10 * time.Millisecond)})
	}
	p := e.sessions["s"].info.Peers[0]
	if p.State != StateCompleted || p.Bytes != 300 || p.AverageBytesPerSecond <= 0 {
		t.Fatalf("after the last Emit: %+v", p)
	}
}
