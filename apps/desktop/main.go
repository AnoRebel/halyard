// Command halyard-desktop is the Halyard desktop app: the shared interface in
// a system webview, plus what a browser can't do (tray, keychain,
// notifications, the transfer engine in-process).
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	coreevents "github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/AnoRebel/halyard/apps/desktop/internal/about"
	"github.com/AnoRebel/halyard/apps/desktop/internal/core"
	"github.com/AnoRebel/halyard/apps/desktop/internal/glass"
	"github.com/AnoRebel/halyard/apps/desktop/internal/help"
	"github.com/AnoRebel/halyard/apps/desktop/internal/links"
	"github.com/AnoRebel/halyard/apps/desktop/internal/mobile"
	"github.com/AnoRebel/halyard/apps/desktop/internal/notify"
	"github.com/AnoRebel/halyard/apps/desktop/internal/quick"
	"github.com/AnoRebel/halyard/apps/desktop/internal/scheme"
	"github.com/AnoRebel/halyard/apps/desktop/internal/shell"
	"github.com/AnoRebel/halyard/apps/desktop/internal/updater"
	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/update"
	"github.com/AnoRebel/halyard/core/pkg/version"
)

// eventLink tells the window a halyard:// link was opened (links.Opened).
// The shell's events (internal/shell) cover the rest.
const eventLink = "halyard:link"

// eventFilesDropped carries the paths of files dropped on the window.
const eventFilesDropped = "halyard:files-dropped"

// eventShared: another app shared files or text with Halyard (Android);
// links.Service.TakeShared has them.
const eventShared = "halyard:shared"

// eventThemes: synced themes changed (another device's edit).
const eventThemes = "halyard:themes"

// The generated frontend. `all:` is required: Nuxt puts its chunks in _nuxt
// and translations in _locales, which a plain embed skips, and the window
// would open onto a blank page. embed_test.go guards it.
//
// The docs site's build, copied in by bun run embed:docs: offline Help.
//
//go:embed all:docs
var docsBuild embed.FS

//go:embed all:frontend/dist
var assets embed.FS

// The tray icons (rendered by build/icons/generate.sh): one colour for macOS,
// which recolours it for light and dark menu bars; the full-colour mark
// elsewhere, because Linux and Windows panels don't recolour, and a black
// icon disappears on a dark panel.
var (
	//go:embed build/tray-template.png
	trayTemplate []byte
	//go:embed build/tray.png
	trayColour []byte
)

// trayName names the tray. On Linux it becomes the StatusNotifierItem Id,
// Title and ToolTip, and panels that resolve icons by name (waybar) look up
// this name in the icon theme; the packages install build/linux/icons there.
// Left empty, Wails would call it "Wails".
const trayName = "Halyard"

const appID = "net.anorebel.halyard"

const onIOS = runtime.GOOS == "ios"

// Where updates come from, set by release builds with -ldflags -X
// main.<name>=...; empty in development builds, which then never check.
// updateManifest may contain {{channel}}; updateKey is the base64 release
// public key (developer guide: Signed releases). HALYARD_UPDATE_MANIFEST
// points at another manifest for trying an update locally: what it offers
// must still be signed with updateKey.
var (
	updateManifest string
	updateKey      string
	releasePage    string
)

// updateFirstCheck delays the first background check: the app's first
// moments are for the user, not a request about itself.
const updateFirstCheck = time.Minute

// revealFallback shows the window even if the page never says it painted
// (it failed to load): a window that never appears is worse than a flash.
const revealFallback = 3 * time.Second

// eventChangelog opens the full changelog (ShellDialogs).
const eventChangelog = "halyard:changelog"

func appMenu(openChangelog func(), docs *help.Service) *application.Menu {
	m := application.NewMenu()
	m.AddRole(application.AppMenu)
	m.AddRole(application.FileMenu)
	m.AddRole(application.EditMenu) // copy and paste shortcuts in the page
	m.AddRole(application.WindowMenu)
	h := m.AddSubmenu("Help")
	if docs.Available() {
		h.Add("Halyard Help").OnClick(func(*application.Context) { docs.Open() })
	}
	h.Add("What's new").OnClick(func(*application.Context) { openChangelog() })
	return m
}

// launchLink is the halyard: link the program was started with, on the
// systems that pass links as arguments.
func launchLink(goos string, args []string) (string, bool) {
	if goos == "darwin" || len(args) < 2 {
		return "", false
	}
	return links.Find(args[1:])
}

func main() {
	dev := device() // Android only; first, as it sets where files go on phones
	state, err := core.DefaultStateDir()
	if err != nil {
		log.Fatal(err)
	}
	// The engine, or the running `halyard daemon` (internal/core).
	// As in the CLI: HALYARD_FILE_KEY_STORE=1 keeps the device key in a 0600
	// file instead of the OS keychain, and HALYARD_PEER_PORT is the port other
	// devices listen on. Auto-resume: a setting later (off).
	cfg := engine.Config{FileKeyStore: os.Getenv("HALYARD_FILE_KEY_STORE") == "1"}
	if p := os.Getenv("HALYARD_PEER_PORT"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65536 {
			cfg.PeerPort = n
		} else {
			log.Printf("ignoring HALYARD_PEER_PORT=%q: not a port number", p)
		}
	}
	if dev != nil {
		cfg.OpenSource = dev.Open
	}
	if dev != nil || onIOS {
		cfg.Overlays = []engine.OverlaySource{} // no Tailscale or NetBird command to ask
	}
	sessions := core.NewService(cfg)
	if dev != nil {
		core.UsePickers(sessions, dev.Pick, func(string) (string, error) { return dev.PickFolder() })
	}
	phonePickers(sessions)
	notifier := notifications.New()
	quiet := &notify.Quiet{} // Do not disturb, set from the tray (internal/shell)
	linkSvc := &links.Service{}
	ctx, stop := context.WithCancel(context.Background())
	manifest := updateManifest
	if m := os.Getenv("HALYARD_UPDATE_MANIFEST"); m != "" {
		manifest = m
	}
	var pinned []byte
	if updateKey != "" {
		k, err := update.ParsePublicKey(updateKey)
		if err != nil {
			log.Fatalf("the built-in update key: %v", err) // a broken release build
		}
		pinned = k
	}
	updates := updater.NewService(manifest, pinned, version.Version, releasePage, filepath.Join(state, "updates.json"))
	if dev != nil {
		updater.UsePhone(updates, updater.Phone{Dir: mobile.UpdateDir(state), Source: dev.Source, Install: dev.Install})
	}

	var window application.Window
	var app *application.App
	show := func() {
		if window != nil {
			window.Show()
			window.Focus()
		}
	}
	// A link only shows its flow in the window; the user confirms there.
	openLink := func(raw string) {
		o := linkSvc.Open(raw)
		show()
		app.Event.Emit(eventLink, o)
	}
	docs, _ := fs.Sub(docsBuild, "docs")
	helpSvc := help.NewService(docs)
	quickSvc := &quick.Service{}
	services := []application.Service{
		application.NewService(&about.Service{}),
		application.NewService(sessions),
		application.NewService(linkSvc),
		application.NewService(updates),
		application.NewService(helpSvc),
		application.NewService(quickSvc),
		application.NewService(mobile.NewBackground(dev)),
	}
	if dev == nil { // Android's notifications come from dev
		services = append(services, application.NewService(notifier))
	}
	app = application.New(application.Options{
		Name: "Halyard",
		// Shown by the About item in macOS' own menu.
		Description: "Send files and text between your devices, privately.\nVersion " + version.Version,
		Assets:      application.AssetOptions{Handler: help.Assets(application.AssetFileServerFS(assets), docs)},
		Services:    services,
		// Sessions stay resumable; an attached daemon keeps running.
		OnShutdown: func() { stop(); sessions.Close() },
		// Launching it again shows the running one: two copies would mean two
		// engines over one session store.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: appID,
			// On Linux and Windows a halyard:// link starts the program with
			// the link as its argument, which lands here when it's running.
			OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
				if raw, ok := links.Find(d.Args); ok {
					openLink(raw)
					return
				}
				if files, ok := quick.Files(d.Args, d.WorkingDir); ok {
					quick.Open(quickSvc, files)
					return
				}
				show()
			},
		},
		Linux: application.LinuxOptions{ApplicationID: appID},
		// Help is a page of the same window there: swiping from the edge goes back.
		IOS:                         application.IOSOptions{EnableBackForwardNavigationGestures: true, DisableInspectable: true},
		DisableDefaultSignalHandler: onIOS, // it crashes there
		// The tray keeps it running when the window closes.
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
	})
	core.StartService(sessions, state, cfg) // a second copy has ended by now

	// macOS always has a menu bar: ours, so its Help menu isn't Wails'
	// default (a link to wails.io). On Linux and Windows a menu would add a
	// bar to the window; the in-app Help menu has the same items there.
	if runtime.GOOS == "darwin" {
		app.Menu.Set(appMenu(func() { show(); app.Event.Emit(eventChangelog) }, helpSvc))
	}

	help.Attach(helpSvc, app)

	// The last look's page background, so the window shows that colour, not
	// a fixed one, until the page paints (no dark flash for a light look).
	saved, _ := shell.LoadSettings(state)
	bgR, bgG, bgB := shell.CanvasRGB(saved.Canvas)
	// look gives a window the saved background.
	look := func(o *application.WebviewWindowOptions) {
		o.BackgroundColour = application.NewRGB(bgR, bgG, bgB)
		if saved.Translucent {
			// The page draws its own background, mostly opaque (data-window in
			// the frontend's window.css). Blur: a material on macOS, acrylic on
			// Windows, a request to the compositor on Linux (glass.Clear).
			o.BackgroundType = application.BackgroundTypeTranslucent
			o.BackgroundColour = application.NewRGBA(0, 0, 0, 0)
			o.Mac.Backdrop = application.MacBackdropTranslucent
			o.Mac.TranslucentMaterial = application.NSVisualEffectMaterialUnderWindowBackground
			o.Windows.BackdropType = application.Acrylic
			if saved.Sharp {
				o.BackgroundType = application.BackgroundTypeTransparent
				o.Mac.Backdrop = application.MacBackdropTransparent
			}
		}
	}
	winOpts := application.WebviewWindowOptions{
		Title:     "Halyard",
		Width:     1000,
		Height:    720,
		MinWidth:  560,
		MinHeight: 480,
		// Files dropped on the window go to the Send panel (eventFilesDropped).
		EnableFileDrop: true,
		URL:            "/",
		// Opened at login with "Start in the tray": the tray only.
		// Shown once the page has painted (shell.RevealWhenPainted), so
		// the web view's first, unpainted frame is never on screen.
		Hidden: true,
	}
	look(&winOpts)
	window = app.Window.NewWithOptions(winOpts)
	quick.Attach(quickSvc, app, look)
	if saved.Translucent {
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			application.InvokeAsync(func() { glass.Clear(!saved.Sharp) })
		})
	}

	window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		app.Event.Emit(eventFilesDropped, e.Context().DroppedFiles())
	})

	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayTemplate)
	} else {
		tray.SetIcon(trayColour)
		tray.SetLabel(trayName) // set before Run: the Linux Id can't change later
	}
	// The menu, tooltip, closing and Do not disturb: internal/shell.
	var src shell.Sessions
	if c := sessions.Core(); c != nil { // not a typed nil: the shell checks for nil
		src = c
	}
	sh := shell.New(ctx, app, window, tray, state, appID, src, quiet)
	sh.QuickSend = func() { quick.Open(quickSvc, nil) }
	if dev == nil && !onIOS {
		shell.StartQuick(sh)
	}
	// Started to send files: only the small window.
	wd, _ := os.Getwd()
	toSend, sending := quick.Files(os.Args, wd)
	if sending {
		quick.Open(quickSvc, toSend)
	}
	if sending || shell.StartHidden(state, os.Args) {
		shell.ShowWithoutTray(sh, 20*time.Second)
	} else {
		shell.RevealWhenPainted(sh, revealFallback)
	}
	app.RegisterService(application.NewService(sh))

	// A link that started the app. On Linux and Windows it is an argument,
	// kept for the page to take (links.Service.Pending); Wails' own event
	// there only sees a lone argument containing "://". On macOS it arrives
	// as an "open URL" event.
	if raw, ok := launchLink(runtime.GOOS, os.Args); ok {
		linkSvc.Open(raw)
	}
	// A downloaded .exe or AppImage registers halyard:// for this user
	// (internal/scheme). Release builds only: a development build would
	// claim links for a binary that is about to go away.
	if updateManifest != "" {
		go func() {
			if err := scheme.Register(); err != nil {
				log.Printf("halyard:// links: %v", err)
			}
			shell.RefreshLogin(sh)
		}()
	}
	if runtime.GOOS == "darwin" {
		app.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(e *application.ApplicationEvent) {
			openLink(e.Context().URL())
		})
		// Finder's Open With, or files dropped on the Dock icon; one event each.
		app.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
			quick.Open(quickSvc, []string{e.Context().Filename()})
		})
	}

	if c := sessions.Core(); c != nil {
		phoneRun(ctx, app, c, openLink)
	} else {
		phoneRun(ctx, app, nil, openLink)
	}

	// Notifications follow the core's events, attached or in-process.
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		c := sessions.Core()
		if c == nil {
			return // the window says why the engine didn't start
		}
		go notify.Follow(ctx, c, func(ev coreevents.Event) {
			if ev.Kind == coreevents.Themes {
				app.Event.Emit(eventThemes) // another device's theme edit: the window reloads them
			}
		})
		if dev != nil {
			go notify.Run(ctx, c, quiet, dev.Notify)
			go dev.KeepRunning(ctx, c)
			return
		}
		if ok, err := notifier.RequestNotificationAuthorization(); err != nil || !ok {
			log.Printf("notifications are off: %v", err)
			return
		}
		go notify.Run(ctx, c, quiet, func(n notify.Notice) {
			if phoneNotify(n.Title, n.Body) {
				return
			}
			err := notifier.SendNotification(notifications.NotificationOptions{
				ID: "session-" + n.Session, Title: n.Title, Body: n.Body,
				Data: map[string]any{"session": n.Session},
			})
			if err != nil {
				log.Printf("notification: %v", err)
			}
		})
	})
	notifier.OnNotificationResponse(func(r notifications.NotificationResult) {
		if id, ok := r.Response.UserInfo["session"].(string); ok {
			show()
			app.Event.Emit(shell.EventOpenSession, id)
		}
		if _, ok := r.Response.UserInfo["update"]; ok {
			show()
			app.Event.Emit(shell.EventUpdateNotice)
		}
	})

	if dev != nil {
		// What Halyard was opened with, at the start and while it runs.
		opened := func() {
			in, err := dev.Intents()
			if err != nil {
				log.Printf("opened with: %v", err)
			}
			for _, o := range in {
				switch {
				case o.Link != "":
					openLink(o.Link)
				case o.Session != "":
					ev := shell.EventOpenSession
					switch o.Do {
					case notify.DoCancel:
						ev = shell.EventCancelSession
					case notify.DoChoose:
						ev = shell.EventChooseFiles
					}
					app.Event.Emit(ev, o.Session)
					if c := sessions.Core(); c != nil && o.Do == notify.DoRetry {
						mobile.Act(ctx, c, map[string]string{"do": o.Do, "session": o.Session})
					}
				default:
					linkSvc.Share(links.Shared{Files: o.Sources, Text: o.Text, To: o.To})
					app.Event.Emit(eventShared)
				}
			}
		}
		app.Event.On(mobile.EventPicked, func(e *application.CustomEvent) { dev.OnPicked(e.Data) })
		app.Event.On(mobile.EventFolder, func(e *application.CustomEvent) { dev.OnFolder(e.Data) })
		app.Event.On(mobile.EventAction, func(e *application.CustomEvent) {
			if c := sessions.Core(); c != nil {
				go mobile.Act(ctx, c, e.Data)
			}
		})
		app.Event.On(mobile.EventIntent, func(*application.CustomEvent) { go opened() })
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { go opened() })
	}

	// Updates check only once the app is up, as the settings say.
	if err := updater.Use(updates, app.Updater); err != nil {
		log.Printf("updates are off: %v", err)
	} else {
		updater.Start(ctx, updates, updateFirstCheck, func(f updater.Found) bool {
			if off, _ := quiet.Silenced(time.Now()); off {
				return false
			}
			title := "Halyard " + f.Version + " is available"
			if dev != nil {
				dev.Notify(notify.Notice{Title: title, Body: f.Body})
				return true
			}
			if err := notifier.SendNotification(notifications.NotificationOptions{
				ID: "update", Title: title, Body: f.Body, Data: map[string]any{"update": f.Version},
			}); err != nil {
				log.Printf("notification: %v", err) // the window still shows it
			}
			return true
		})
	}

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
