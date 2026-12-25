//go:build !linux && !windows

package filemenu

// Offered is whether this system's menus can be changed here.
const Offered = false

// On is whether the entries are there.
func On() bool { return false }

func add(string) error { return nil }
func remove() error    { return nil }
