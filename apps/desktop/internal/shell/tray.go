package shell

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/AnoRebel/halyard/apps/desktop/internal/login"
	"github.com/AnoRebel/halyard/apps/desktop/internal/notify"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	corevents "github.com/AnoRebel/halyard/core/pkg/events"
)

// Events the window listens for.
const (
	EventAskClose      = "halyard:ask-close"      // first close: keep running in the tray, or quit?
	EventConfirmQuit   = "halyard:confirm-quit"   // quitting with transfers running (count)
	EventNavigate      = "halyard:navigate"       // show a screen (route)
	EventOpenSession   = "halyard:open-session"   // show a transfer (session ID)
	EventCancelSession = "halyard:cancel-session" // show it and ask whether to cancel it
	EventChooseFiles   = "halyard:choose-files"   // show it and list its files to choose from
	EventVisibility    = "halyard:visibility"     // the tray changed visibility
	EventUpdates       = "halyard:updates"        // show Settings → Updates and look for one
	EventUpdateNotice  = "halyard:update-notice"  // show what the found update brings
	EventAbout         = "halyard:about"          // show the About dialog
)

// AtLoginArg is passed by the login item, so "Start in the tray" applies
// only to starts at login.
const AtLoginArg = "--at-login"

// Sessions is what the shell needs from the core (the daemon client).
type Sessions interface {
	Sessions(ctx context.Context) ([]engine.SessionInfo, error)
	Session(ctx context.Context, id string) (engine.SessionInfo, error)
	Pause(ctx context.Context, id string) (engine.SessionInfo, error)
	Resume(ctx context.Context, id string) (engine.SessionInfo, error)
	Events(ctx context.Context) (<-chan corevents.Event, error)
	Visibility(ctx context.Context) (engine.Visibility, error)
	ShowFor(ctx context.Context, d time.Duration) (engine.Visibility, error)
	ReceiveSettings(ctx context.Context) (engine.ReceiveSettings, error)
	SetReceiveSettings(ctx context.Context, s engine.ReceiveSettings) (engine.ReceiveSettings, error)
}

// Shell owns the tray and the window's close button, and is bound to the
// window for the close, quit and startup settings.
type Shell struct {
	QuickSend func() // opens the quick send window; set before the app runs
	app       *application.App
	win       application.Window
	tray      *application.SystemTray
	state     string
	appID     string
	core      Sessions // nil if the engine didn't start
	quiet     *notify.Quiet
	mu        sync.Mutex
	settings  Settings
	vis       Visibility
	live      map[string]*Transfer
	order     []string
	painted   time.Time
	queued    bool
	quitting  bool
	reveal    sync.Once
	revealing bool // the window waits for Painted

	// How this window was made; settings holds the next one.
	translucent, sharp bool
}

// New takes over the window's close button, puts the menu on tray and
// follows the core's transfers until ctx is done. core may be nil (the
// engine didn't start): the tray then has no transfers to show. Register
// the result as a service: the window calls its exported methods.
func New(ctx context.Context, app *application.App, win application.Window, tray *application.SystemTray, state, appID string, core Sessions, quiet *notify.Quiet) *Shell {
	s := &Shell{app: app, win: win, tray: tray, state: state, appID: appID, core: core, quiet: quiet, live: map[string]*Transfer{}}
	st, err := LoadSettings(state)
	if err != nil {
		log.Printf("desktop settings: %v (using defaults)", err)
	}
	s.settings = st
	s.translucent, s.sharp = s.settings.Translucent, s.settings.Sharp
	quiet.Until(s.settings.MutedUntil)
	s.expireMuteLater()
	win.RegisterHook(events.Common.WindowClosing, s.onClose)
	// Shown from elsewhere (a link, a notification): Show/Hide follows. Not
	// every platform sends these, so the shell's own show/hide repaint too.
	win.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) { s.repaint() })
	win.OnWindowEvent(events.Common.WindowHide, func(*application.WindowEvent) { s.repaint() })
	tray.OnClick(func() { s.do(ActToggle) })
	s.paint()
	go s.follow(ctx)
	go s.VisibilityChanged()
	return s
}

// VisibilityChanged reads the device's visibility again and repaints; the
// window calls it after changing it in Settings.
func (s *Shell) VisibilityChanged() {
	if s.core == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v, err := s.core.Visibility(ctx)
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	s.mu.Lock()
	s.vis = Visibility{Known: true, Hidden: v.Hidden, Visible: v.Visible, Until: v.Until}
	s.mu.Unlock()
	if d := time.Until(v.Until); d > 0 { // hidden again then: say so
		time.AfterFunc(d+time.Second, s.VisibilityChanged)
	}
	s.repaint()
}

// visibility carries out a visibility action from the tray.
func (s *Shell) visibility(act string) {
	if s.core == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var err error
	switch act {
	case ActShowFor:
		_, err = s.core.ShowFor(ctx, 10*time.Minute)
	case ActShowOff:
		_, err = s.core.ShowFor(ctx, 0)
	case ActHide, ActUnhide:
		var rs engine.ReceiveSettings
		if rs, err = s.core.ReceiveSettings(ctx); err == nil {
			rs.Hidden = act == ActHide
			_, err = s.core.SetReceiveSettings(ctx, rs)
		}
		if err == nil && act == ActUnhide {
			_, err = s.core.ShowFor(ctx, 0)
		}
	}
	if err != nil {
		log.Printf("tray: %v", err)
	}
	// The engine's visibility event updates the tray and Settings.
}

// StartHidden reports whether this start should open without a window.
func StartHidden(state string, args []string) bool {
	st, _ := LoadSettings(state)
	for _, a := range args {
		if a == AtLoginArg {
			return st.StartInTray
		}
	}
	return false
}

// follow keeps the tray's transfers current until ctx is done.
func (s *Shell) follow(ctx context.Context) {
	if s.core == nil {
		return
	}
	if list, err := s.core.Sessions(ctx); err == nil {
		for _, i := range list {
			s.note(i)
		}
		s.repaint()
	}
	for ctx.Err() == nil {
		if evs, err := s.core.Events(ctx); err == nil {
			for ev := range evs {
				s.onEvent(ctx, ev)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Shell) onEvent(ctx context.Context, ev corevents.Event) {
	if ev.Kind == corevents.Visibility { // changed anywhere: Settings, the CLI, the daemon API
		if s.app != nil {
			s.app.Event.Emit(EventVisibility, nil)
		}
		s.VisibilityChanged()
		return
	}
	s.mu.Lock()
	t := s.live[ev.Session]
	if t != nil && ev.Kind == corevents.Progress && ev.TotalBytes > 0 {
		t.Percent, t.Paused, t.Waiting = int(ev.Bytes*100/ev.TotalBytes), false, false
		s.mu.Unlock()
		s.repaint()
		return
	}
	s.mu.Unlock()
	if ev.Kind == corevents.Progress && t != nil {
		return
	}
	if i, err := s.core.Session(ctx, ev.Session); err == nil {
		s.note(i)
		s.repaint()
	}
}

// note adds, updates or drops a session from the tray's list.
func (s *Shell) note(i engine.SessionInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i.State != engine.StateRunning && i.State != engine.StatePaused && i.State != engine.StateWaiting && i.State != engine.StateQueued {
		if _, ok := s.live[i.ID]; ok {
			delete(s.live, i.ID)
			for k, id := range s.order {
				if id == i.ID {
					s.order = append(s.order[:k], s.order[k+1:]...)
					break
				}
			}
		}
		return
	}
	t := s.live[i.ID]
	if t == nil {
		t = &Transfer{ID: i.ID, Percent: -1}
		s.live[i.ID] = t
		s.order = append(s.order, i.ID)
	}
	t.Label, t.Paused, t.Waiting = label(i), i.State == engine.StatePaused, i.State == engine.StateWaiting
	t.Queued = i.State == engine.StateQueued
	t.Speed, t.ETA, t.Receiving = i.BytesPerSecond, i.ETASeconds, i.Direction == "receive"
	var done int64
	for _, p := range i.Peers {
		done += p.Bytes
	}
	if n := int64(len(i.Peers)); n > 0 && i.TotalBytes > 0 {
		t.Percent = int(min(100, done*100/(i.TotalBytes*n)))
	}
}

func label(i engine.SessionInfo) string {
	var names []string
	for _, p := range i.Peers {
		n := p.Name
		if n == "" && len(p.ID) >= 8 {
			n = p.ID[:8]
		}
		names = append(names, n)
	}
	who := strings.Join(names, ", ")
	if len(names) > 2 {
		who = fmt.Sprintf("%s +%d", names[0], len(names)-1)
	}
	arrow := "→"
	if i.Direction == "receive" {
		arrow = "←"
	}
	return fmt.Sprintf("%s %s %s", content(i), arrow, who)
}

// content names what a transfer holds, as the window does.
func content(i engine.SessionInfo) string {
	if len(i.Names) == 0 {
		return notify.Size(i.TotalBytes)
	}
	name := i.Names[0]
	if r := []rune(name); len(r) > 30 { // the menu is as wide as its longest line
		name = string(r[:29]) + "…"
	}
	if n := len(i.Names) - 1; n > 0 {
		return fmt.Sprintf("%s and %d more", name, n)
	}
	return name
}

func (s *Shell) transfers() []Transfer {
	out := make([]Transfer, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, *s.live[id])
	}
	return out
}

func (s *Shell) running() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, t := range s.live {
		if !t.Paused {
			n++
		}
	}
	return n
}

// repaintEvery limits menu rebuilds: replacing a menu while it is open
// closes it on Linux, and progress arrives many times a second.
const repaintEvery = 750 * time.Millisecond

func (s *Shell) repaint() {
	s.mu.Lock()
	if s.queued {
		s.mu.Unlock()
		return
	}
	wait := repaintEvery - time.Since(s.painted)
	s.queued = true
	s.mu.Unlock()
	time.AfterFunc(max(wait, 0), func() {
		s.mu.Lock()
		s.queued, s.painted = false, time.Now()
		s.mu.Unlock()
		// The tray is a native widget: touch it only on the UI thread.
		application.InvokeAsync(s.paint)
	})
}

func (s *Shell) paint() {
	s.mu.Lock()
	ts := s.transfers()
	muted, vis, clock := s.settings.MutedUntil, s.vis, s.settings.Clock
	s.mu.Unlock()
	st := MenuState{Shown: s.win.IsVisible(), Transfers: ts, MutedUntil: muted, Visibility: vis, Now: time.Now(), Clock: clock}
	m := application.NewMenu()
	s.render(m, BuildMenu(st))
	s.tray.SetMenu(m)
	s.tray.SetTooltip(Tooltip(runtime.GOOS, ts))
}

func (s *Shell) render(m *application.Menu, items []Item) {
	for _, it := range items {
		switch {
		case it.Label == "":
			m.AddSeparator()
		case it.Sub != nil:
			s.render(m.AddSubmenu(it.Label), it.Sub)
		default:
			act := it.Action
			m.Add(literal(runtime.GOOS, it.Label)).SetEnabled(it.Enabled).OnClick(func(*application.Context) { s.do(act) })
		}
	}
}

func (s *Shell) show() {
	s.win.Show()
	s.win.Focus()
	s.repaint()
}

func (s *Shell) hide() {
	s.win.Hide()
	s.repaint()
}

// do carries out a tray action.
func (s *Shell) do(act string) {
	switch {
	case act == ActToggle:
		if s.win.IsVisible() {
			s.hide()
		} else {
			s.show()
		}
	case act == ActSend:
		s.openQuick()
	case strings.HasPrefix(act, ActOpen):
		s.show()
		s.app.Event.Emit(EventOpenSession, strings.TrimPrefix(act, ActOpen))
	case strings.HasPrefix(act, "route:"):
		s.show()
		s.app.Event.Emit(EventNavigate, strings.TrimPrefix(act, "route:"))
	case act == ActUpdates:
		s.show()
		s.app.Event.Emit(EventUpdates)
	case act == ActAbout:
		s.show()
		s.app.Event.Emit(EventAbout)
	case act == ActPauseAll || act == ActResumeAll:
		go s.all(act == ActPauseAll)
	case act == ActMuteHour:
		s.mute(time.Now().Add(time.Hour))
	case act == ActMuteDay:
		s.mute(tomorrow(time.Now()))
	case act == ActUnmute:
		s.mute(time.Time{})
	case act == ActHide || act == ActUnhide || act == ActShowFor || act == ActShowOff:
		go s.visibility(act)
	case act == ActQuit:
		s.requestQuit()
	}
}

func queuedFirst(i engine.SessionInfo) int {
	if i.State == engine.StateQueued {
		return 0
	}
	return 1
}

func (s *Shell) all(pause bool) {
	if s.core == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list, err := s.core.Sessions(ctx)
	if err != nil {
		return
	}
	// Waiting ones first: pausing a running one would start the next.
	slices.SortStableFunc(list, func(a, b engine.SessionInfo) int {
		return cmp.Compare(queuedFirst(a), queuedFirst(b))
	})
	for _, i := range list {
		var err error
		switch {
		case i.Direction != "send": // only the sender can stop and go on
		case pause && (i.State == engine.StateRunning || i.State == engine.StateQueued):
			_, err = s.core.Pause(ctx, i.ID)
		case !pause && i.State == engine.StatePaused:
			_, err = s.core.Resume(ctx, i.ID)
		}
		if err != nil {
			log.Printf("tray: %v", err)
		}
		if i2, err := s.core.Session(ctx, i.ID); err == nil {
			s.note(i2)
		}
	}
	s.repaint()
}

func (s *Shell) mute(until time.Time) {
	s.quiet.Until(until)
	s.mu.Lock()
	s.settings.MutedUntil = until
	st := s.settings
	s.mu.Unlock()
	if err := st.Save(s.state); err != nil {
		log.Printf("desktop settings: %v", err)
	}
	s.expireMuteLater()
	s.repaint()
}

// expireMuteLater turns the menu back when Do not disturb runs out.
func (s *Shell) expireMuteLater() {
	if d := time.Until(s.settings.MutedUntil); d > 0 {
		time.AfterFunc(d+time.Second, s.repaint)
	}
}

func (s *Shell) onClose(e *application.WindowEvent) {
	s.mu.Lock()
	quitting, closeAs := s.quitting, s.settings.Close
	s.mu.Unlock()
	if quitting {
		return
	}
	e.Cancel()
	switch decide(closeAs, trayHost(), s.running()) {
	case Hide:
		s.hide()
	case Ask:
		s.app.Event.Emit(EventAskClose)
	case ConfirmQuit:
		s.app.Event.Emit(EventConfirmQuit, s.running())
	case LetClose:
		s.Quit()
	}
}

func (s *Shell) requestQuit() {
	if n := s.running(); n > 0 {
		s.show()
		s.app.Event.Emit(EventConfirmQuit, n)
		return
	}
	s.Quit()
}

// --- bound to the window ---

// View is the startup and closing settings as the window shows them.
type View struct {
	Close       string `json:"close"` // "", "tray" or "quit"
	StartInTray bool   `json:"startInTray"`
	Translucent bool   `json:"translucent"` // from the next start; see Shell.Window
	Blur        bool   `json:"blur"`        // from the next start, when translucent
	Opacity     int    `json:"opacity"`     // percent; 0 is the look's default
	OpenAtLogin bool   `json:"openAtLogin"`
	LoginError  string `json:"loginError,omitempty"` // the platform can't do it
}

// Settings returns the current settings. Opening at login is asked of
// the platform, so one removed by hand shows as off.
func (s *Shell) Settings() View {
	s.mu.Lock()
	v := View{Close: s.settings.Close, StartInTray: s.settings.StartInTray, Translucent: s.settings.Translucent, Blur: !s.settings.Sharp, Opacity: s.settings.Opacity}
	s.mu.Unlock()
	on, err := s.openAtLogin()
	v.OpenAtLogin = on && err == nil
	if err != nil {
		v.LoginError = err.Error()
	}
	return v
}

func (s *Shell) save(change func(*Settings)) error {
	s.mu.Lock()
	change(&s.settings)
	st := s.settings
	s.mu.Unlock()
	return st.Save(s.state)
}

// SetClose sets what closing the window does ("tray", "quit", or "" to ask again).
func (s *Shell) SetClose(close string) error {
	if close != CloseTray && close != CloseQuit {
		close = CloseAsk
	}
	return s.save(func(st *Settings) { st.Close = close })
}

// AnswerClose records the answer to the first-close question and acts on it.
func (s *Shell) AnswerClose(close string) error {
	if err := s.SetClose(close); err != nil {
		return err
	}
	if close == CloseTray {
		s.hide()
		return nil
	}
	s.requestQuit()
	return nil
}

// RevealWhenPainted shows s's hidden window once the page calls Painted, or
// after fallback if it never does. A function, not a method, so the page
// can't call it (Wails binds a service's exported methods).
func RevealWhenPainted(s *Shell, fallback time.Duration) {
	s.mu.Lock()
	s.revealing = true
	s.mu.Unlock()
	time.AfterFunc(fallback, s.Painted)
}

// Painted is called by the page after its first paint; the first call shows
// a window that RevealWhenPainted is holding back. Later calls do nothing,
// so a hidden window (tray) stays hidden on reload.
func (s *Shell) Painted() {
	s.reveal.Do(func() {
		s.mu.Lock()
		waiting := s.revealing
		s.mu.Unlock()
		if waiting {
			s.show()
		}
	})
}

// SetCanvas takes the page background of the look now showing (#rrggbb):
// the window uses it at once and at the next start, before the page paints.
// A translucent window keeps its clear background and only saves the colour.
func (s *Shell) SetCanvas(hex string) error {
	hex = strings.ToLower(hex)
	if !validCanvas(hex) {
		return fmt.Errorf("not a #rrggbb colour: %q", hex)
	}
	if !s.translucent {
		r, g, b := CanvasRGB(hex)
		s.win.SetBackgroundColour(application.NewRGB(r, g, b))
	}
	s.mu.Lock()
	same := s.settings.Canvas == hex
	s.mu.Unlock()
	if same {
		return nil
	}
	return s.save(func(st *Settings) { st.Canvas = hex })
}

// SetClock takes how the page shows times (its resolved time format
// setting: "12h" or "24h"), so the tray shows them the same way.
func (s *Shell) SetClock(clock string) error {
	if clock != Clock12 && clock != Clock24 {
		return fmt.Errorf("not a clock: %q", clock)
	}
	s.mu.Lock()
	same := s.settings.Clock == clock
	s.mu.Unlock()
	if same {
		return nil
	}
	if err := s.save(func(st *Settings) { st.Clock = clock }); err != nil {
		return err
	}
	s.repaint()
	return nil
}

// WindowView is how the open window was made and its background's opacity.
type WindowView struct {
	Translucent bool `json:"translucent"` // the page lets its background show through
	Blur        bool `json:"blur"`
	Opacity     int  `json:"opacity"` // percent; 0 is the look's default
}

// Window returns how this window was made.
func (s *Shell) Window() WindowView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return WindowView{Translucent: s.translucent, Blur: !s.sharp, Opacity: s.settings.Opacity}
}

// SetTranslucent sets whether the window is translucent from the next start.
func (s *Shell) SetTranslucent(on bool) error {
	return s.save(func(st *Settings) { st.Translucent = on })
}

// SetBlur sets whether what shows through is blurred, from the next start.
func (s *Shell) SetBlur(on bool) error {
	return s.save(func(st *Settings) { st.Sharp = !on })
}

// SetOpacity sets the page background's opacity in percent; 0 is the look's
// default. The page applies it at once.
func (s *Shell) SetOpacity(percent int) error {
	if percent != 0 && (percent < MinOpacity || percent > 100) {
		return fmt.Errorf("opacity is %d to 100 percent, not %d", MinOpacity, percent)
	}
	return s.save(func(st *Settings) { st.Opacity = percent })
}

// SetStartInTray sets whether a start at login opens without a window.
func (s *Shell) SetStartInTray(on bool) error {
	return s.save(func(st *Settings) { st.StartInTray = on })
}

func (s *Shell) openAtLogin() (bool, error) {
	if own, ok := login.For(s.appID, AtLoginArg); ok && own.Enabled() {
		return true, nil
	}
	return s.app.Autostart.IsEnabled()
}

// RefreshLogin points a login item at this copy, in case it was moved or an
// earlier version registered one that doesn't work. A function, not a
// method, so the page can't call it.
func RefreshLogin(s *Shell) {
	if on, err := s.openAtLogin(); err != nil || !on {
		return
	}
	if err := s.SetOpenAtLogin(true); err != nil {
		log.Printf("opening at login: %v", err)
	}
}

// ShowWithoutTray opens the window after wait if nothing shows tray icons:
// a start without a window would leave no sign of Halyard. The wait lets the
// desktop's panel start at sign-in.
func ShowWithoutTray(s *Shell, wait time.Duration) {
	time.AfterFunc(wait, func() {
		if !trayHost() && !s.win.IsVisible() {
			s.show()
		}
	})
}

// SetOpenAtLogin registers or removes the login item.
func (s *Shell) SetOpenAtLogin(on bool) error {
	if own, ok := login.For(s.appID, AtLoginArg); ok {
		// First, or macOS would open Halyard twice. It also takes away what
		// an earlier version registered.
		err := s.app.Autostart.Disable()
		if !on {
			return errors.Join(err, own.Disable())
		}
		return own.Enable()
	}
	if !on {
		return s.app.Autostart.Disable()
	}
	return s.app.Autostart.EnableWithOptions(application.AutostartOptions{
		Identifier: s.appID, // recognisable in the system's login settings
		Arguments:  []string{AtLoginArg},
	})
}

// Quit quits now; the window calls it once the user confirmed. Sessions
// stay resumable.
func (s *Shell) Quit() {
	s.mu.Lock()
	s.quitting = true
	s.mu.Unlock()
	s.app.Quit()
}
