//go:build !linux || android

package shell

// trayHost: macOS and Windows always show tray icons.
func trayHost() bool { return true }
