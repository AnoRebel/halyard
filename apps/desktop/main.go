// Command halyard-desktop is the Halyard desktop app: the shared interface in
// a system webview, plus what a browser can't do (tray, keychain,
// notifications, the transfer engine in-process).
package main

import (
	"embed"
	"log"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/AnoRebel/halyard/apps/desktop/internal/about"
	"github.com/AnoRebel/halyard/apps/desktop/internal/core"
	"github.com/AnoRebel/halyard/core/pkg/engine"
)

// The generated frontend. `all:` is required: Nuxt puts its chunks in _nuxt
// and translations in _locales, which a plain embed skips, and the window
// would open onto a blank page. embed_test.go guards it.
//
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

func main() {
	state, err := core.DefaultStateDir()
	if err != nil {
		log.Fatal(err)
	}
	// The engine, or the running `halyard daemon` (internal/core).
	// As in the CLI: HALYARD_FILE_KEY_STORE=1 keeps the device key in a 0600
	// file instead of the OS keychain. Auto-resume: a setting later (off).
	sessions := core.NewService(state, engine.Config{FileKeyStore: os.Getenv("HALYARD_FILE_KEY_STORE") == "1"})

	var window application.Window
	app := application.New(application.Options{
		Name:        "Halyard",
		Description: "Encrypted, resumable transfers between your devices.",
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Services: []application.Service{
			application.NewService(&about.Service{}),
			application.NewService(sessions),
		},
		// Sessions stay resumable; an attached daemon keeps running.
		OnShutdown: sessions.Close,
		// Launching it again shows the running one: two copies would mean two
		// engines over one session store.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: appID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					window.Show()
					window.Focus()
				}
			},
		},
		Linux: application.LinuxOptions{ApplicationID: appID},
		// The tray keeps it running when the window closes.
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
	})

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Halyard",
		Width:     1000,
		Height:    720,
		MinWidth:  560,
		MinHeight: 480,
		// Harbor's dark canvas, so the window doesn't flash white before the
		// page paints.
		BackgroundColour: application.NewRGB(0x0b, 0x15, 0x20),
		URL:              "/",
	})

	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayTemplate)
	} else {
		tray.SetIcon(trayColour)
		tray.SetLabel(trayName) // set before Run: the Linux Id can't change later
	}
	// On Linux the name is the tooltip's title and this is the line under it;
	// macOS and Windows show only this.
	tooltip := trayName
	if runtime.GOOS == "linux" {
		tooltip = "Encrypted, resumable transfers"
	}
	tray.SetTooltip(tooltip)
	menu := application.NewMenu()
	menu.Add("Show Halyard").OnClick(func(*application.Context) { window.Show(); window.Focus() })
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(func() { window.Show(); window.Focus() })

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
