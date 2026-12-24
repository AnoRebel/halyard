package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/AnoRebel/halyard/apps/desktop/internal/mobile"
)

var started atomic.Bool

// Android loads the app as a library: Wails calls main once Java is ready,
// and again for every new window in the same process. Android rebuilds the
// window when, say, the wallpaper's colours change. The app that is already
// running, with its transfers, goes on in the new window (MainActivity's
// onDestroy leaves it alone), so main runs once.
func init() {
	application.RegisterAndroidMain(func() {
		if !started.Swap(true) {
			main()
		}
	})
}

// bridgeKey marks our requests among the secure storage keys: Wails has no
// way to add a call from Go to Java, so HalyardBridge.java answers this one.
const bridgeKey = "halyard:"

// device sets up what Go can't find out by itself on Android, before
// anything reads it, and returns the way to the rest.
func device() *mobile.Device {
	files := application.Android.StoragePath()
	if files == "" {
		log.Fatal("Android gave no storage folder")
	}
	tmp := filepath.Join(files, "tmp")
	os.RemoveAll(tmp) // left by a run that was killed
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		log.Printf("temporary folder: %v", err)
	}
	for k, v := range map[string]string{
		"TMPDIR":        tmp,
		"HALYARD_STATE": filepath.Join(files, "halyard"),
		// The app's own folder, which no other app can read and backups
		// leave out (the manifest's allowBackup).
		"HALYARD_FILE_KEY_STORE": "1",
		// Apps may add files here without asking for a permission
		// (Android 11, the oldest version the app installs on).
		"XDG_DOWNLOAD_DIR": "/storage/emulated/0/Download",
	} {
		os.Setenv(k, v)
	}
	return mobile.New(func(req string) (string, error) {
		reply, ok, err := application.Android.SecureGet(bridgeKey + req)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errors.New("the Android side did not answer")
		}
		return mobile.Reply(reply)
	})
}
