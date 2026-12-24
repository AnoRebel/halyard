//go:build !linux || gtk3

// Package glass lets a translucent window show what is behind it where the
// toolkit's own theme would cover it.
package glass

// Clear does nothing: only GTK 4 themes paint behind the page.
func Clear() {}
