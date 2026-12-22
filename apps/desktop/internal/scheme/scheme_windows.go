package scheme

import "golang.org/x/sys/windows/registry"

// key is the per-user class; no administrator rights needed.
const key = `Software\Classes\` + Name

func register(exe string) error {
	want := windowsCommand(exe)
	if k, err := registry.OpenKey(registry.CURRENT_USER, key+`\shell\open\command`, registry.QUERY_VALUE); err == nil {
		have, _, err := k.GetStringValue("")
		k.Close()
		if err == nil && have == want {
			return nil
		}
	}
	for _, v := range []struct{ path, name, value string }{
		{key, "", "URL:Halyard"},
		{key, "URL Protocol", ""},
		{key + `\DefaultIcon`, "", `"` + exe + `",0`},
		{key + `\shell\open\command`, "", want},
	} {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, v.path, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = k.SetStringValue(v.name, v.value)
		k.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
