package main

import (
	"io/fs"
	"os"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/docsite"
)

// The docs are copied in by bun run embed:docs (CI does, and sets
// HALYARD_REQUIRE_DOCS=1); a plain local build has none.
func TestDocsEmbedded(t *testing.T) {
	docs, _ := fs.Sub(docsBuild, "docs")
	if !docsite.Present(docs) {
		if os.Getenv("HALYARD_REQUIRE_DOCS") == "1" {
			t.Fatal("no docs in this build: run bun run embed:docs first")
		}
		t.Skip("no docs embedded (bun run embed:docs)")
	}
	assets, _ := fs.Glob(docs, "_nuxt/*.js")
	if len(assets) == 0 {
		t.Fatal("the docs have no scripts: an incomplete copy")
	}
	if _, err := fs.Stat(docs, "user-guide/desktop-app.html"); err != nil {
		t.Fatalf("a user guide page is missing: %v", err)
	}
}
