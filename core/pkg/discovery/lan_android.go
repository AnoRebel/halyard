package discovery

// platform fills in what the mDNS library can't find out on Android.
func (l *LAN) platform() {
	if l.conns == nil {
		l.ifaces, l.addrs = anetIfaces{}, anetIPs
		l.conns = newIfaceConns(l.ifaces)
	}
}
