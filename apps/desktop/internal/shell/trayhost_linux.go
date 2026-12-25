//go:build linux && !android

package shell

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

// trayHost reports whether something shows tray icons: a panel, or on GNOME
// an extension. When it can't be asked, it is taken to be there.
func trayHost() bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return true
	}
	defer c.Close()
	var has bool
	err = c.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has)
	return err != nil || has
}
