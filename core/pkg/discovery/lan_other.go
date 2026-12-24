//go:build !android

package discovery

// platform: the mDNS library finds the interfaces itself.
func (l *LAN) platform() {}
