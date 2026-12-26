//go:build !ios

package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/AnoRebel/halyard/apps/desktop/internal/core"
	"github.com/AnoRebel/halyard/apps/desktop/internal/mobile"
)

// What only an iPhone needs (platform_ios.go).
func phonePickers(*core.Service)                                            {}
func phoneRun(context.Context, *application.App, mobile.Core, func(string)) {}
func phoneNotify(string, string) bool                                       { return false }
