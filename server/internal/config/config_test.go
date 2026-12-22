package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func write(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "halyard.toml")
	os.WriteFile(p, []byte(s), 0o600)
	return p
}

func TestDefaultsSelfHostUnlimited(t *testing.T) {
	c, err := Load("", env(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Profile != SelfHost || c.Listen != ":8080" || c.STUNListen != ":3478" || c.Quota != (Quota{}) {
		t.Fatalf("%+v", c)
	}
}

func TestDemoProfile(t *testing.T) {
	c, err := Load("", env(map[string]string{"HALYARD_SERVER_PROFILE": "demo"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	q := c.Quota
	if q.SessionBytes == 0 || q.DayBytes == 0 || q.Bandwidth == 0 || q.ConcurrentRelays == 0 || q.RelayTTL == 0 || q.RequestsPerMinute == 0 {
		t.Fatalf("demo quota has an unlimited value: %+v", q)
	}
	// A demo file may loosen one limit; the others keep their defaults.
	p := write(t, "profile = \"demo\"\n[quota]\nday_bytes = \"10GB\"\nrelay_ttl = \"0\"\n")
	c, err = Load(p, env(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Quota.DayBytes != 10e9 || c.Quota.RelayTTL != 0 || c.Quota.SessionBytes != q.SessionBytes {
		t.Fatalf("%+v", c.Quota)
	}
}

func TestPrecedenceFileEnvFlag(t *testing.T) {
	p := write(t, "listen = \"127.0.0.1:1\"\ndata_dir = \"/file\"\ntoken = \"t\"\n[quota]\nconcurrent_relays = 2\n[stats]\nmetrics_token = \"m\"\n")
	c, err := Load(p, env(map[string]string{
		"HALYARD_SERVER_LISTEN":                  "127.0.0.1:2",
		"HALYARD_SERVER_QUOTA_CONCURRENT_RELAYS": "3",
		"HALYARD_SERVER_QUOTA_RELAY_TTL":         "30m",
	}), map[string]string{"listen": "127.0.0.1:3"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:3" || c.DataDir != "/file" || c.Quota.ConcurrentRelays != 3 || c.Quota.RelayTTL != Duration(30*time.Minute) {
		t.Fatalf("%+v", c)
	}
	if out := c.Redacted().TOML(); strings.Contains(out, "token = 't'") || strings.Contains(out, "metrics_token = 'm'") || !strings.Contains(out, "(set)") {
		t.Fatalf("token not redacted:\n%s", out)
	}
}

// Every invalid setting is reported by name (and line, from a file).
func TestInvalidConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		file string
		env  map[string]string
		want string
	}{
		"unknown key":  {file: "listen = \":1\"\n\n[quota]\nday_byte = \"1GB\"\n", want: "halyard.toml:4:1: quota.day_byte: toml: unknown field"},
		"bad size":     {file: "[quota]\nsession_bytes = \"lots\"\n", want: "quota.session_bytes"},
		"bad duration": {file: "[quota]\nrelay_ttl = \"soon\"\n", want: "quota.relay_ttl"},
		"bad profile":  {file: "profile = \"cloud\"\n", want: "profile: \"cloud\""},
		"bad listen":   {file: "listen = \"8080\"\n", want: "listen: \"8080\""},
		"bad env int":  {env: map[string]string{"HALYARD_SERVER_QUOTA_CONCURRENT_RELAYS": "many"}, want: "quota.concurrent_relays (HALYARD_SERVER_QUOTA_CONCURRENT_RELAYS)"},
		"negative":     {file: "[quota]\nrequests_per_minute = -1\n", want: "quota.requests_per_minute"},
		"syntax":       {file: "listen = \n", want: "halyard.toml:1:"},
		"open metrics": {file: "[stats]\nmetrics_listen = \":9100\"\n", want: "stats.metrics_listen"},
	} {
		p := ""
		if tc.file != "" {
			p = write(t, tc.file)
		}
		_, err := Load(p, env(tc.env), nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// The example file in deploy/ stays valid.
func TestExampleConfig(t *testing.T) {
	if _, err := Load("../../../deploy/halyard.example.toml", func(string) string { return "" }, nil); err != nil {
		t.Fatal(err)
	}
}
