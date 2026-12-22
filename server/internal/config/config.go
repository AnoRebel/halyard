// Package config loads halyard-server settings: profile defaults, then a
// TOML file, then HALYARD_SERVER_* environment variables, then flags.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/AnoRebel/halyard/core/pkg/units"
)

// Profiles.
const (
	SelfHost = "self-host" // no transfer limits unless configured
	Demo     = "demo"      // public demo: quotas on
)

// Config is the server configuration. Zero quota values mean unlimited.
type Config struct {
	Profile    string `toml:"profile"`     // self-host | demo
	Listen     string `toml:"listen"`      // HTTP address
	STUNListen string `toml:"stun_listen"` // UDP address for STUN; "" disables
	DataDir    string `toml:"data_dir"`    // SQLite database and spool
	Token      string `toml:"token"`       // instance token devices must present; "" = open
	AdminToken string `toml:"admin_token"` // admin API bearer token; "" = admin API off
	WebDir     string `toml:"web_dir"`     // serve the web app from this directory instead of the embedded build
	DocsDir    string `toml:"docs_dir"`    // serve the docs at /docs/ from this directory instead of the embedded build
	// TrustForwardedFor takes the client address from the last
	// X-Forwarded-For entry; set it only behind a reverse proxy that sets it.
	TrustForwardedFor bool `toml:"trust_forwarded_for"`
	// UsageRetentionDays is how long per-day usage counters are kept; 0
	// keeps them.
	UsageRetentionDays int `toml:"usage_retention_days"`
	// AdvisoryCheck looks for newer Halyard releases daily and tells the
	// admin (log and admin API); it never updates the server. Off by
	// default: the check is a request to the release host.
	AdvisoryCheck   bool    `toml:"advisory_check"`
	AdvisoryChannel string  `toml:"advisory_channel"` // stable | beta
	Quota           Quota   `toml:"quota"`
	Plugins         Plugins `toml:"plugins"`
	Stats           Stats   `toml:"stats"`
}

// Stats configures the server's own statistics: aggregate counters only
// (sessions and bytes by path, mode and result, per UTC day), never
// devices, addresses or file names. Everything is off by default.
type Stats struct {
	// Enabled keeps the counters in the database (GET /v1/admin/stats).
	Enabled bool `toml:"enabled"`
	// IncludeAnonymous counts anonymous sessions in the detailed counters
	// and metrics too; without it they only add to the daily total.
	IncludeAnonymous bool `toml:"include_anonymous"`
	// MetricsListen serves Prometheus /metrics on this separate address
	// (e.g. 127.0.0.1:9100); "" serves none there.
	MetricsListen string `toml:"metrics_listen"`
	// MetricsToken, when set, is the bearer token /metrics needs on
	// MetricsListen.
	MetricsToken string `toml:"metrics_token"`
	// MetricsOnMain also serves /metrics on the main listener, behind the
	// admin token.
	MetricsOnMain bool `toml:"metrics_on_main"`
}

// Plugins configures server plugins (installed with halyard-server
// plugin, kept under data_dir/plugins).
type Plugins struct {
	// Enabled loads the enabled plugins at start: auth plugins can refuse
	// a device's sign-in.
	Enabled bool `toml:"enabled"`
	// DropStorage names a storage-backend plugin that keeps finished
	// drops instead of data_dir/drops.
	DropStorage string `toml:"drop_storage"`
}

// Quota limits relay and upload use.
type Quota struct {
	SessionBytes      Size     `toml:"session_bytes"`       // per relayed or uploaded session
	DayBytes          Size     `toml:"day_bytes"`           // per device and per IP, per UTC day
	Bandwidth         Size     `toml:"bandwidth"`           // bytes per second, per relay side
	ConcurrentRelays  int      `toml:"concurrent_relays"`   // open relays per device
	RelayTTL          Duration `toml:"relay_ttl"`           // longest a relay or upload lives
	RequestsPerMinute int      `toml:"requests_per_minute"` // per device and per IP
	DropTTL           Duration `toml:"drop_ttl"`            // longest a store-and-forward drop is kept
	DropStorage       Size     `toml:"drop_storage"`        // bytes all drops may take on disk
}

// Size is a byte count written like "500MB" or "2GiB"; "0" or "" means
// unlimited.
type Size int64

func (s *Size) UnmarshalText(b []byte) error {
	t := strings.TrimSpace(string(b))
	if t == "" || t == "0" || strings.EqualFold(t, "unlimited") {
		*s = 0
		return nil
	}
	n, err := units.ParseSize(t)
	*s = Size(n)
	return err
}

func (s Size) MarshalText() ([]byte, error) {
	if s == 0 {
		return []byte("unlimited"), nil
	}
	return []byte(units.Format(int64(s))), nil
}

// Duration is written like "1h" or "30m"; "0" means unlimited.
type Duration time.Duration

func (d *Duration) UnmarshalText(b []byte) error {
	t := strings.TrimSpace(string(b))
	if t == "" || t == "0" || strings.EqualFold(t, "unlimited") {
		*d = 0
		return nil
	}
	v, err := time.ParseDuration(t)
	if err != nil || v < 0 {
		return fmt.Errorf("invalid duration %q (examples: 30m, 24h)", t)
	}
	*d = Duration(v)
	return nil
}

func (d Duration) MarshalText() ([]byte, error) {
	if d == 0 {
		return []byte("unlimited"), nil
	}
	return []byte(time.Duration(d).String()), nil
}

// Defaults returns the settings of a profile.
func Defaults(profile string) Config {
	c := Config{Profile: profile, Listen: ":8080", STUNListen: ":3478", DataDir: "halyard-data", UsageRetentionDays: 30, AdvisoryChannel: "stable"}
	if profile == Demo {
		c.Quota = Quota{
			SessionBytes:      500 * 1000 * 1000,
			DayBytes:          2 * 1000 * 1000 * 1000,
			Bandwidth:         5 * 1000 * 1000,
			ConcurrentRelays:  4,
			RelayTTL:          Duration(time.Hour),
			RequestsPerMinute: 120,
			DropTTL:           Duration(24 * time.Hour),
			DropStorage:       5 * 1000 * 1000 * 1000,
		}
	}
	return c
}

// EnvPrefix starts every environment variable: HALYARD_SERVER_LISTEN,
// HALYARD_SERVER_QUOTA_DAY_BYTES, and so on.
const EnvPrefix = "HALYARD_SERVER_"

// Load builds the configuration: the profile's defaults, the TOML file at
// path (if not ""), environment variables (getenv), then the flag values in
// flags (setting name → value, e.g. "listen", "quota.day_bytes"). Errors
// name the setting.
func Load(path string, getenv func(string) string, flags map[string]string) (Config, error) {
	var file []byte
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return Config{}, err
		}
		file = b
	}
	// The profile picks the defaults, so find it first.
	profile := SelfHost
	if file != nil {
		var p struct {
			Profile string `toml:"profile"`
		}
		if err := toml.Unmarshal(file, &p); err == nil && p.Profile != "" {
			profile = p.Profile
		}
	}
	if v := getenv(EnvPrefix + "PROFILE"); v != "" {
		profile = v
	}
	if v, ok := flags["profile"]; ok && v != "" {
		profile = v
	}
	if profile != SelfHost && profile != Demo {
		return Config{}, fmt.Errorf("profile: %q is not a profile (self-host or demo)", profile)
	}
	c := Defaults(profile)
	if file != nil {
		d := toml.NewDecoder(bytes.NewReader(file)).DisallowUnknownFields()
		if err := d.Decode(&c); err != nil {
			return Config{}, fileError(path, err)
		}
	}
	for _, f := range fields(&c) {
		if v := getenv(f.env); v != "" {
			if err := f.set(v); err != nil {
				return Config{}, fmt.Errorf("%s (%s): %w", f.key, f.env, err)
			}
		}
	}
	for _, f := range fields(&c) {
		if v, ok := flags[f.key]; ok {
			if err := f.set(v); err != nil {
				return Config{}, fmt.Errorf("%s (flag): %w", f.key, err)
			}
		}
	}
	c.Profile = profile
	return c, c.Validate()
}

func fileError(path string, err error) error {
	var de *toml.DecodeError
	if errors.As(err, &de) {
		row, col := de.Position()
		key := strings.Join(de.Key(), ".")
		if key != "" {
			return fmt.Errorf("%s:%d:%d: %s: %v", path, row, col, key, de)
		}
		return fmt.Errorf("%s:%d:%d: %v", path, row, col, de)
	}
	var se *toml.StrictMissingError
	if errors.As(err, &se) {
		var keys []string
		for _, e := range se.Errors {
			row, _ := e.Position()
			keys = append(keys, fmt.Sprintf("%s (line %d)", strings.Join(e.Key(), "."), row))
		}
		return fmt.Errorf("%s: unknown setting %s", path, strings.Join(keys, ", "))
	}
	return fmt.Errorf("%s: %w", path, err)
}

// Validate checks values that decode but make no sense.
func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return fmt.Errorf("listen: %q is not HOST:PORT", c.Listen)
	}
	if c.STUNListen != "" {
		if _, _, err := net.SplitHostPort(c.STUNListen); err != nil {
			return fmt.Errorf("stun_listen: %q is not HOST:PORT (or empty to disable)", c.STUNListen)
		}
	}
	if c.DataDir == "" {
		return errors.New("data_dir: required")
	}
	if c.Quota.ConcurrentRelays < 0 {
		return errors.New("quota.concurrent_relays: must be 0 (unlimited) or more")
	}
	if c.Quota.RequestsPerMinute < 0 {
		return errors.New("quota.requests_per_minute: must be 0 (unlimited) or more")
	}
	if c.UsageRetentionDays < 0 {
		return errors.New("usage_retention_days: must be 0 (keep all) or more")
	}
	if c.Stats.MetricsListen != "" {
		host, _, err := net.SplitHostPort(c.Stats.MetricsListen)
		if err != nil {
			return fmt.Errorf("stats.metrics_listen: %q is not HOST:PORT (or empty to disable)", c.Stats.MetricsListen)
		}
		ip := net.ParseIP(host)
		loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
		if !loopback && c.Stats.MetricsToken == "" {
			return fmt.Errorf("stats.metrics_listen: %q is reachable from other machines; set stats.metrics_token, or listen on 127.0.0.1", c.Stats.MetricsListen)
		}
	}
	if c.AdvisoryChannel != "stable" && c.AdvisoryChannel != "beta" {
		return fmt.Errorf("advisory_channel: %q is not stable or beta", c.AdvisoryChannel)
	}
	return nil
}

// Redacted is c with tokens hidden, for printing.
func (c Config) Redacted() Config {
	if c.Token != "" {
		c.Token = "(set)"
	}
	if c.AdminToken != "" {
		c.AdminToken = "(set)"
	}
	if c.Stats.MetricsToken != "" {
		c.Stats.MetricsToken = "(set)"
	}
	return c
}

// TOML encodes c.
func (c Config) TOML() string {
	b, _ := toml.Marshal(c)
	return string(b)
}

type field struct {
	key, env string
	set      func(string) error
}

// fields lists every setting with its TOML key and environment variable.
func fields(c *Config) []field {
	var out []field
	var walk func(v reflect.Value, prefix string)
	walk = func(v reflect.Value, prefix string) {
		t := v.Type()
		for i := range t.NumField() {
			name := t.Field(i).Tag.Get("toml")
			key := prefix + name
			fv := v.Field(i)
			if fv.Kind() == reflect.Struct {
				walk(fv, key+".")
				continue
			}
			out = append(out, field{
				key: key,
				env: EnvPrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "_")),
				set: func(s string) error { return setValue(fv, s) },
			})
		}
	}
	walk(reflect.ValueOf(c).Elem(), "")
	return out
}

func setValue(v reflect.Value, s string) error {
	if u, ok := v.Addr().Interface().(interface{ UnmarshalText([]byte) error }); ok {
		return u.UnmarshalText([]byte(s))
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return fmt.Errorf("%q is not true or false", s)
		}
		v.SetBool(b)
	case reflect.Int:
		n, err := strconv.Atoi(s)
		if err != nil {
			return fmt.Errorf("%q is not a whole number", s)
		}
		v.SetInt(int64(n))
	default:
		return fmt.Errorf("unsupported setting type %s", v.Kind())
	}
	return nil
}
