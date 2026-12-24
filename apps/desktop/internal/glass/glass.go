//go:build !linux || gtk3 || android

// Package glass lets a translucent window show what is behind it where the
// toolkit's own theme would cover it.
package glass

// Clear does nothing: only GTK 4 themes paint behind the page, and other
// systems take blur as a window option.
func Clear(blur bool) {}
