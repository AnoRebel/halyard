//go:build !android && !ios

package main

import "github.com/AnoRebel/halyard/apps/desktop/internal/mobile"

// device is nil: everything the app needs is in Wails and Go.
func device() *mobile.Device { return nil }
