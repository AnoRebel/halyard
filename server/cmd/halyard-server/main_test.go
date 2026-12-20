package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCmd(args []string, env map[string]string) (int, string, string) {
	var o, e bytes.Buffer
	code := run(args, func(k string) string { return env[k] }, &o, &e)
	return code, o.String(), e.String()
}

func TestCheckConfig(t *testing.T) {
	code, out, _ := runCmd([]string{"--check-config", "--profile", "demo"}, nil)
	if code != 0 || !strings.Contains(out, "profile demo") || !strings.Contains(out, "relay_ttl = '1h0m0s'") {
		t.Fatalf("%d %s", code, out)
	}
	p := filepath.Join(t.TempDir(), "c.toml")
	os.WriteFile(p, []byte("[quota]\nbandwith = \"1MB\"\n"), 0o600)
	code, _, errOut := runCmd([]string{"--check-config"}, map[string]string{"HALYARD_SERVER_CONFIG": p})
	if code != 2 || !strings.Contains(errOut, "quota.bandwith") {
		t.Fatalf("%d %s", code, errOut)
	}
	if code, out, _ := runCmd([]string{"--version"}, nil); code != 0 || !strings.HasPrefix(out, "halyard-server ") {
		t.Fatalf("%d %s", code, out)
	}
	if code, _, _ := runCmd([]string{"--nope"}, nil); code != 2 {
		t.Fatal(code)
	}
}
