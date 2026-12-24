package daemon

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/events"
	"github.com/AnoRebel/halyard/core/pkg/foldersync"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/plugin"
	"github.com/AnoRebel/halyard/core/pkg/remotefs"
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/themes"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/transport"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

// The OpenAPI document lives in core/api so the docs site can bundle it.
const openapiFile = "../../api/daemon.openapi.json"

type openapiDoc struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"schemas"`
	} `json:"components"`
}

// TestOpenAPIMatchesRoutes fails when a route is added, removed, or renamed
// without updating openapi.json, or when a documented type's JSON fields
// drift from the Go structs.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	raw, err := os.ReadFile(openapiFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc openapiDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var documented []string
	for path, ops := range doc.Paths {
		for method := range ops {
			if method == "parameters" {
				continue
			}
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}
	routes := slices.Clone(Routes)
	slices.Sort(routes)
	slices.Sort(documented)
	if !slices.Equal(routes, documented) {
		t.Errorf("daemon.openapi.json routes differ from daemon.Routes:\n spec:   %v\n routes: %v", documented, routes)
	}

	for name, v := range map[string]any{
		"SendRequest":      engine.SendRequest{},
		"Target":           engine.Target{},
		"SessionInfo":      engine.SessionInfo{},
		"PeerView":         engine.PeerView{},
		"PeerConnections":  engine.PeerConnections{},
		"Connection":       engine.Connection{},
		"Measurement":      engine.Measurement{},
		"ConnectionResult": engine.ConnectionResult{},
		"Endpoint":         transport.Endpoint{},
		"Attempt":          transport.Attempt{},
		"PeerState":        engine.PeerState{},
		"InlineText":       manifest.InlineText{},
		"Event":            events.Event{},
		"GrantRequest":     GrantRequest{},
		"Root":             remotefs.Root{},
		"Entry":            remotefs.Entry{},
		"RemoteResult":     remotefs.Result{},
		"SyncRequest":      SyncRequest{},
		"SyncEdit":         SyncEdit{},
		"SyncResult":       foldersync.Result{},
		"ThemeSettings":    themes.Settings{},
		"Theme":            themes.Theme{},
		"ReceiveSettings":  engine.ReceiveSettings{},
		"TransferLimits":   engine.TransferLimits{},
		"SessionFile":      engine.SessionFile{},
		"ZipFile":          zipview.Entry{},
		"Choice":           transfer.Choice{},
		"PluginManifest":   plugin.Manifest{},
		"PluginInfo":       plugin.Info{},
		"Stats":            Stats{},
		"StatsSettings":    stats.Settings{},
		"StatsTotals":      stats.Totals{},
		"StatsRow":         stats.Row{},
	} {
		var fields []string
		rt := reflect.TypeOf(v)
		for i := range rt.NumField() {
			if tag, _, _ := strings.Cut(rt.Field(i).Tag.Get("json"), ","); tag != "" && tag != "-" {
				fields = append(fields, tag)
			}
		}
		var props []string
		for p := range doc.Components.Schemas[name].Properties {
			props = append(props, p)
		}
		slices.Sort(fields)
		slices.Sort(props)
		if !slices.Equal(fields, props) {
			t.Errorf("schema %s: spec has %v, Go has %v", name, props, fields)
		}
	}
}
