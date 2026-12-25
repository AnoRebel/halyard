package filemenu

import (
	"errors"

	"golang.org/x/sys/windows/registry"

	"github.com/AnoRebel/halyard/apps/desktop/internal/quick"
)

// Offered is whether this system's menus can be changed here.
const Offered = true

// Per-user classes, for any file and for folders. With several selected,
// Windows starts Halyard once for each, and they end up in one window.
var keys = []string{`Software\Classes\*\shell\Halyard.Send`, `Software\Classes\Directory\shell\Halyard.Send`}

// On is whether the entries are there.
func On() bool {
	for _, k := range keys {
		if h, err := registry.OpenKey(registry.CURRENT_USER, k, registry.QUERY_VALUE); err == nil {
			h.Close()
			return true
		}
	}
	return false
}

func add(exe string) error {
	for _, k := range keys {
		for _, v := range []struct{ key, name, value string }{
			{k, "", Name},
			{k, "Icon", `"` + exe + `",0`},
			{k + `\command`, "", `"` + exe + `" ` + quick.SendArg + ` "%1"`},
		} {
			h, _, err := registry.CreateKey(registry.CURRENT_USER, v.key, registry.SET_VALUE)
			if err != nil {
				return err
			}
			err = h.SetStringValue(v.name, v.value)
			h.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func remove() error {
	var errs []error
	for _, k := range keys {
		for _, d := range []string{k + `\command`, k} { // a key with subkeys can't be deleted
			if err := registry.DeleteKey(registry.CURRENT_USER, d); err != nil && !errors.Is(err, registry.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
