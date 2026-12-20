package main

import (
	"io/fs"
	"regexp"
	"testing"
)

// A Wails build succeeds whether or not the frontend made it in; these check
// the embed itself, so a lost `all:` prefix fails here and not as a blank
// window.
func TestEmbeddedFrontend(t *testing.T) {
	page, err := assets.ReadFile("frontend/dist/index.html")
	if err != nil {
		t.Fatalf("no index.html embedded: %v", err)
	}
	for _, dir := range []string{"frontend/dist/_nuxt", "frontend/dist/_locales"} {
		if entries, err := fs.ReadDir(assets, dir); err != nil || len(entries) == 0 {
			t.Errorf("%s missing or empty (is the embed missing `all:`?): %v", dir, err)
		}
	}
	// Every chunk the page asks for is in the binary.
	for _, m := range regexp.MustCompile(`/(_nuxt/[^"']+\.(?:js|css))`).FindAllStringSubmatch(string(page), -1) {
		if _, err := assets.ReadFile("frontend/dist/" + m[1]); err != nil {
			t.Errorf("index.html asks for %s, which is not embedded", m[1])
		}
	}
	if len(trayTemplate) == 0 || len(trayColour) == 0 {
		t.Error("a tray icon is missing")
	}
}
