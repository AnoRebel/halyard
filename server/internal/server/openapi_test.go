package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AnoRebel/halyard/server/internal/hub"
	"github.com/AnoRebel/halyard/server/internal/store"
)

// TestOpenAPIMatchesRoutes fails when an API route is added, removed, or
// renamed without updating server/api/server.openapi.json, or when a
// documented type's JSON fields drift from the Go structs. Routes are read
// from the registrations in the source, so none can be missed.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../api/server.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var documented []string
	for path, ops := range doc.Paths {
		for method := range ops {
			if method != "parameters" {
				documented = append(documented, strings.ToUpper(method)+" "+path)
			}
		}
	}

	pattern := regexp.MustCompile(`HandleFunc\("([A-Z]+ /[^"]*)"`)
	files, _ := filepath.Glob("../*/*.go")
	var routes []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range pattern.FindAllStringSubmatch(string(src), -1) {
			routes = append(routes, m[1])
		}
	}
	if len(routes) < 10 {
		t.Fatalf("found only %d routes in the source; the pattern no longer matches", len(routes))
	}
	slices.Sort(routes)
	slices.Sort(documented)
	if !slices.Equal(routes, documented) {
		t.Errorf("server.openapi.json differs from the registered routes:\n spec:   %v\n routes: %v", documented, routes)
	}

	for name, v := range map[string]any{"PublicConfig": PublicConfig{}, "Limits": Limits{}, "Settings": Settings{}, "Ban": store.Ban{}, "AdvisoryStatus": AdvisoryStatus{},
		"StatsView": StatsView{}, "StatsSettings": hub.StatsSettings{}, "StatRow": store.StatRow{}} {
		var fields, props []string
		rt := reflect.TypeOf(v)
		for _, f := range reflect.VisibleFields(rt) { // embedded structs' fields too
			if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag != "" && tag != "-" && !f.Anonymous {
				fields = append(fields, tag)
			}
		}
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
