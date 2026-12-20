module github.com/AnoRebel/halyard/apps/desktop

go 1.27.5

require (
	github.com/AnoRebel/halyard/core v0.0.0
	github.com/wailsapp/wails/v3 v3.1.0
)

require (
	github.com/coder/websocket v1.8.17 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
)

replace github.com/AnoRebel/halyard/core => ../../core
