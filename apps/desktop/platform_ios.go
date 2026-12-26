package main

import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/AnoRebel/halyard/apps/desktop/internal/core"
	"github.com/AnoRebel/halyard/apps/desktop/internal/iphone"
	"github.com/AnoRebel/halyard/apps/desktop/internal/mobile"
	"github.com/AnoRebel/halyard/core/pkg/engine"
)

// WailsIOSMain is what Wails' app delegate calls once iOS has started the
// app (build/ios/main.m).
//
//export WailsIOSMain
func WailsIOSMain() { main() }

// device sets up what Go can't find out by itself on an iPhone, before
// anything reads it. It returns nil: mobile.Device is Android's.
func device() *mobile.Device {
	files := application.IOS.StoragePath()
	home, err := os.UserHomeDir()
	if files == "" || err != nil {
		log.Fatal("iOS gave no storage folder")
	}
	state := filepath.Join(files, "halyard")
	if err := os.MkdirAll(state, 0o700); err != nil {
		log.Fatal(err)
	}
	iphone.NoBackup(state)
	if err := os.Chdir(state); err != nil { // internal/core's socket is relative to it
		log.Fatal(err)
	}
	for k, v := range map[string]string{
		"HALYARD_STATE": state,
		// The app's own folder, which no other app can read.
		"HALYARD_FILE_KEY_STORE": "1",
		// Shown in the Files app, under On My iPhone (Info.plist).
		"XDG_DOWNLOAD_DIR": filepath.Join(home, "Documents"),
	} {
		os.Setenv(k, v)
	}
	return nil
}

var errFolders = errors.New("choosing a folder doesn't work on iPhone and iPad yet")

func phonePickers(s *core.Service) {
	core.UsePickers(s,
		// Files are copied into the app first, so they can be read later.
		func() ([]string, error) {
			return application.Get().Dialog.OpenFile().CanChooseFiles(true).PromptForMultipleSelection()
		},
		// iOS lends a folder until the app closes, so nothing saved could use it.
		func(string) (string, error) { return "", errFolders })
}

// phoneRun passes on links, and while a transfer runs keeps the screen on:
// iOS stops an app soon after it leaves the screen.
func phoneRun(ctx context.Context, app *application.App, c mobile.Core, openLink func(string)) {
	iphone.OnOpen(openLink)
	if c == nil {
		return
	}
	var busy atomic.Bool
	app.Event.OnApplicationEvent(events.IOS.ApplicationDidEnterBackground, func(*application.ApplicationEvent) {
		if busy.Load() {
			application.IOS.BeginBackgroundTask(25) // about as long as iOS allows
		}
	})
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			list, err := c.Sessions(ctx)
			now := err == nil && slices.ContainsFunc(list, func(s engine.SessionInfo) bool { return s.State == engine.StateRunning })
			if busy.Swap(now) != now {
				application.IOS.SetKeepAwake(now)
			}
		}
	}()
}

// phoneNotify shows a notification; false where Wails' own service does.
func phoneNotify(title, body string) bool {
	b, _ := json.Marshal(map[string]any{"title": title, "body": body, "delay": 1})
	application.IOS.PostNotification(string(b)) // asks for permission the first time
	return true
}
