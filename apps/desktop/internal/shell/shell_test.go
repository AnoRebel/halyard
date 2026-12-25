package shell

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	corevents "github.com/AnoRebel/halyard/core/pkg/events"
)

func TestDecide(t *testing.T) {
	cases := []struct {
		close   string
		tray    bool
		running int
		want    Decision
	}{
		{CloseAsk, true, 0, Ask},
		{CloseAsk, true, 2, Ask}, // asking comes first; quitting from there confirms
		{CloseTray, true, 2, Hide},
		{CloseQuit, true, 0, LetClose},
		{CloseQuit, true, 1, ConfirmQuit},
		{CloseTray, false, 0, LetClose}, // no tray: hiding would strand the app
		{CloseTray, false, 1, ConfirmQuit},
	}
	for _, c := range cases {
		if got := decide(c.close, c.tray, c.running); got != c.want {
			t.Errorf("decide(%q, tray=%v, running=%d) = %s, want %s", c.close, c.tray, c.running, got, c.want)
		}
	}
}

func labels(items []Item) []string {
	var out []string
	for _, i := range items {
		out = append(out, i.Label)
	}
	return out
}

func find(items []Item, label string) (Item, bool) {
	for _, i := range items {
		if strings.HasPrefix(i.Label, label) {
			return i, true
		}
	}
	return Item{}, false
}

func TestBuildMenu(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)

	idle := BuildMenu(MenuState{Shown: true, Now: now})
	if idle[0].Label != "Hide Halyard" || idle[0].Action != ActToggle {
		t.Fatalf("first item %+v", idle[0])
	}
	if _, ok := find(idle, "Pause all"); ok {
		t.Fatal("Pause all with no transfers")
	}
	for _, l := range []string{"Send…", "Receive…", "Do not disturb", "Check for updates…", "About Halyard", "Quit Halyard"} {
		if _, ok := find(idle, l); !ok {
			t.Errorf("missing %q in %v", l, labels(idle))
		}
	}
	if last := idle[len(idle)-1]; last.Action != ActQuit {
		t.Fatalf("last item %+v", last)
	}
	dnd, _ := find(idle, "Do not disturb")
	if len(dnd.Sub) != 2 || dnd.Sub[0].Action != ActMuteHour || dnd.Sub[1].Action != ActMuteDay {
		t.Fatalf("do not disturb %+v", dnd)
	}

	var ts []Transfer
	for i := range 7 {
		ts = append(ts, Transfer{ID: string(rune('a' + i)), Label: "f → p", Percent: 40})
	}
	ts[6].Paused = true
	busy := BuildMenu(MenuState{Shown: false, Transfers: ts, Now: now, MutedUntil: now.Add(time.Hour)})
	if busy[0].Label != "Show Halyard" {
		t.Fatal("hidden window should offer Show")
	}
	first, _ := find(busy, "f → p · 40%")
	if first.Action != ActOpen+"a" {
		t.Fatalf("transfer item %+v", first)
	}
	if more, ok := find(busy, "and 2 more…"); !ok || more.Action != ActToggle {
		t.Fatalf("overflow line missing: %v", labels(busy))
	}
	if p, _ := find(busy, "Pause all"); !p.Enabled {
		t.Fatal("Pause all disabled with transfers running")
	}
	if r, _ := find(busy, "Resume all"); !r.Enabled {
		t.Fatal("Resume all disabled with one paused")
	}
	receiving := BuildMenu(MenuState{Transfers: []Transfer{{ID: "a", Receiving: true}}, Now: now})
	if p, _ := find(receiving, "Pause all"); p.Enabled {
		t.Fatal("offers to pause a receive")
	}
	if u, ok := find(busy, "Turn notifications back on (off until 16:00)"); !ok || u.Action != ActUnmute {
		t.Fatalf("muted menu: %v", labels(busy))
	}
	if _, ok := find(busy, "Do not disturb"); ok {
		t.Fatal("offers Do not disturb while already muted")
	}
}

func TestTooltip(t *testing.T) {
	one := []Transfer{{Label: "a.iso → laptop", Percent: 42}, {Label: "b → x", Paused: true}}
	if got := Tooltip("linux", nil); got != "Private file transfers" {
		t.Fatal(got)
	}
	if got := Tooltip("linux", one); got != "a.iso → laptop · 42%" {
		t.Fatal(got)
	}
	if got := transferLine(Transfer{Label: "a", Percent: 40, Speed: 2_500_000, ETA: 75}); got != "a · 40%, 2.5 MB/s, 1m15s left" {
		t.Fatal(got)
	}
	if got := transferLine(Transfer{Label: "x", Waiting: true, Percent: 3}); got != "x · waiting for the other device" {
		t.Fatal(got)
	}
	if got := Tooltip("windows", one); got != "Halyard: a.iso → laptop · 42%" {
		t.Fatal(got)
	}
	two := []Transfer{{Label: "a", Percent: 1}, {Label: "b", Percent: 2}, {Label: "c", Percent: 3}}
	if got := Tooltip("darwin", two); got != "Halyard: 3 transfers: a · 1%; b · 2%" {
		t.Fatal(got)
	}
}

func TestTomorrow(t *testing.T) {
	loc := time.FixedZone("x", 3*3600)
	got := tomorrow(time.Date(2026, 12, 31, 23, 30, 0, 0, loc))
	if want := time.Date(2027, 1, 1, 8, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if s, err := LoadSettings(dir); err != nil || s.Close != CloseAsk || !s.StartInTray {
		t.Fatalf("defaults: %+v %v", s, err)
	}
	// Started at sign-in: the tray only, unless that was turned off. Any
	// other start opens the window.
	for _, c := range []struct {
		tray   bool
		args   []string
		hidden bool
	}{{true, []string{"x", AtLoginArg}, true}, {false, []string{"x", AtLoginArg}, false}, {true, []string{"x"}, false}} {
		if err := (Settings{StartInTray: c.tray}).Save(dir); err != nil {
			t.Fatal(err)
		}
		if got := StartHidden(dir, c.args); got != c.hidden {
			t.Fatalf("%+v: hidden %v", c, got)
		}
	}
	until := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	if err := (Settings{Close: CloseTray, StartInTray: true, MutedUntil: until}).Save(dir); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(dir)
	if err != nil || s.Close != CloseTray || !s.StartInTray || !s.MutedUntil.Equal(until) {
		t.Fatalf("%+v %v", s, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, SettingsFile)); fi.Mode().Perm() != 0o600 {
		t.Fatal("settings file mode", fi.Mode())
	}
	os.WriteFile(filepath.Join(dir, SettingsFile), []byte(`{"close":"explode"}`), 0o600)
	if s, _ := LoadSettings(dir); s.Close != CloseAsk {
		t.Fatal("unknown close value kept")
	}
}

// Visible tray text has no em or en dashes (the product's writing rule).
func TestNoDashes(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	ts := []Transfer{{Label: "a → b", Percent: 5}, {Label: "c", Paused: true}, {Label: "d", Waiting: true, Percent: -1}}
	var texts []string
	var walk func([]Item)
	walk = func(items []Item) {
		for _, it := range items {
			texts = append(texts, it.Label)
			walk(it.Sub)
		}
	}
	for _, s := range []MenuState{{Now: now}, {Shown: true, Transfers: ts, Now: now}, {Transfers: ts, MutedUntil: now.Add(time.Hour), Now: now}} {
		walk(BuildMenu(s))
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		texts = append(texts, Tooltip(goos, nil), Tooltip(goos, ts[:1]), Tooltip(goos, ts))
	}
	for _, s := range texts {
		if strings.ContainsAny(s, "—–") {
			t.Errorf("dash in %q", s)
		}
	}
}

func TestCanvasRGB(t *testing.T) {
	for in, want := range map[string][3]uint8{
		"#f2f3f5": {0xf2, 0xf3, 0xf5},
		"#0E1014": {0x0e, 0x10, 0x14},
		"":        {0x0e, 0x10, 0x14}, // never reported: the default
		"#fff":    {0x0e, 0x10, 0x14},
		"red":     {0x0e, 0x10, 0x14},
		"#12345g": {0x0e, 0x10, 0x14},
	} {
		if r, g, b := CanvasRGB(in); [3]uint8{r, g, b} != want {
			t.Errorf("CanvasRGB(%q) = %v, want %v", in, [3]uint8{r, g, b}, want)
		}
	}
	dir := t.TempDir()
	if err := (Settings{Canvas: "#f2f3f5"}).Save(dir); err != nil {
		t.Fatal(err)
	}
	if s, _ := LoadSettings(dir); s.Canvas != "#f2f3f5" {
		t.Fatalf("canvas not kept: %+v", s)
	}
}

// The visibility item says how the device stands and offers what changes it.
func TestMenuVisibility(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	if _, ok := find(BuildMenu(MenuState{Now: now}), "Visible on my networks"); ok {
		t.Fatal("a visibility item before the engine answered")
	}
	for _, c := range []struct {
		v       Visibility
		label   string
		actions []string
	}{
		{Visibility{Known: true, Visible: true}, "Visible on my networks", []string{ActHide}},
		{Visibility{Known: true, Hidden: true}, "Hidden from devices that aren't paired", []string{ActShowFor, ActUnhide}},
		{Visibility{Known: true, Hidden: true, Visible: true, Until: now.Add(10 * time.Minute)}, "Visible until 15:10", []string{ActShowOff, ActUnhide}},
	} {
		it, ok := find(BuildMenu(MenuState{Visibility: c.v, Now: now}), c.label)
		if !ok {
			t.Fatalf("%+v: no %q", c.v, c.label)
		}
		var acts []string
		for _, s := range it.Sub {
			acts = append(acts, s.Action)
		}
		if !slices.Equal(acts, c.actions) {
			t.Errorf("%q: %v", c.label, acts)
		}
	}
}

// The tray shows times the way the page's time format setting resolved.
func TestTrayClock(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	v := Visibility{Known: true, Hidden: true, Visible: true, Until: now.Add(17 * time.Minute)}
	for clock, want := range map[string]string{Clock24: "Visible until 15:17", Clock12: "Visible until 3:17 PM", "": "Visible until 15:17"} {
		if _, ok := find(BuildMenu(MenuState{Visibility: v, Now: now, Clock: clock}), want); !ok {
			t.Errorf("clock %q: no %q", clock, want)
		}
	}
	tomorrow := now.Add(24 * time.Hour)
	if got := until(now, tomorrow, Clock12); got != "Tue 3:00 PM" {
		t.Errorf("another day, 12-hour: %q", got)
	}
	if got := until(now, tomorrow, Clock24); got != "Tue 15:00" {
		t.Errorf("another day, 24-hour: %q", got)
	}
	dir := t.TempDir()
	if err := (Settings{Clock: Clock12}).Save(dir); err != nil {
		t.Fatal(err)
	}
	if s, err := LoadSettings(dir); err != nil || s.Clock != Clock12 {
		t.Fatalf("kept: %+v %v", s, err)
	}
}

// visCore answers only Visibility; the tray must ask nothing else for a
// visibility event.
type core = Sessions // embedded under another name: a field called Sessions would hide the method

type visCore struct {
	core
	v engine.Visibility
}

func (c visCore) Visibility(context.Context) (engine.Visibility, error) { return c.v, nil }

// TestTrayFollowsVisibilityEvents: hiding the device anywhere else (the
// CLI, the daemon API) reaches the tray through the engine's event.
func TestTrayFollowsVisibilityEvents(t *testing.T) {
	s := &Shell{core: visCore{v: engine.Visibility{Hidden: true}}, queued: true} // queued: no repaint in a test
	s.onEvent(context.Background(), corevents.Event{Kind: corevents.Visibility})
	if want := (Visibility{Known: true, Hidden: true}); s.vis != want {
		t.Fatalf("tray shows %+v, want %+v", s.vis, want)
	}
}

// A translucent window must keep its clear background: SetCanvas would paint
// an opaque colour behind the page. s.win is nil, so painting it panics.
func TestTranslucentKeepsClearBackground(t *testing.T) {
	dir := t.TempDir()
	s := &Shell{state: dir, translucent: true}
	if err := s.SetCanvas("#f2f3f5"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTranslucent(true); err != nil {
		t.Fatal(err)
	}
	if !s.Window().Blur {
		t.Fatal("blur is on unless turned off")
	}
	if err := s.SetBlur(false); err != nil {
		t.Fatal(err)
	}
	if !s.Window().Blur {
		t.Fatal("turning blur off changed the open window's state")
	}
	if err := s.SetOpacity(70); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []int{-1, 1, MinOpacity - 1, 101} {
		if s.SetOpacity(bad) == nil {
			t.Fatalf("opacity %d accepted", bad)
		}
	}
	st, err := LoadSettings(dir)
	if err != nil || !st.Translucent || !st.Sharp || st.Opacity != 70 || st.Canvas != "#f2f3f5" {
		t.Fatalf("saved %+v, %v", st, err)
	}
}

func TestContent(t *testing.T) {
	for _, c := range []struct {
		s    engine.SessionInfo
		want string
	}{
		{engine.SessionInfo{TotalBytes: 2_500_000}, "2.5 MB"},
		{engine.SessionInfo{Names: []string{"a_b.pdf"}}, "a_b.pdf"},
		{engine.SessionInfo{Names: []string{"a", "b", "c"}}, "a and 2 more"},
		{engine.SessionInfo{Names: []string{strings.Repeat("é", 40)}}, strings.Repeat("é", 29) + "…"},
	} {
		if got := content(c.s); got != c.want {
			t.Errorf("content(%v) = %q, want %q", c.s.Names, got, c.want)
		}
	}
	if l, w, m := literal("linux", "a_b&c"), literal("windows", "a_b&c"), literal("darwin", "a_b&c"); l != "a__b&c" || w != "a_b&&c" || m != "a_b&c" {
		t.Errorf("literal: %q %q %q", l, w, m)
	}
}

func TestValidShortcut(t *testing.T) {
	for k, want := range map[string]bool{"Ctrl+Alt+S": true, "Super+F9": true, "Cmd+Shift+H": true, "S": false, "Shift+S": false, "Ctrl+": false, "": false} {
		if got := validShortcut(k); got != want {
			t.Errorf("%q: %v", k, got)
		}
	}
}
