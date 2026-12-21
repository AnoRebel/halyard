//go:build sqlitestats

package main

import (
	"github.com/AnoRebel/halyard/core/pkg/stats"
	"github.com/AnoRebel/halyard/core/pkg/stats/sqlitestats"
)

// Built with -tags sqlitestats, the CLI keeps statistics in SQLite
// (stats.db) instead of stats.jsonl.
func init() {
	openStats = func(stateDir string) stats.Store {
		if s, err := sqlitestats.Open(stateDir); err == nil {
			return s
		}
		return stats.OpenJSONL(stateDir)
	}
}
