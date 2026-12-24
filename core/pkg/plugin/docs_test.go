package plugin

import (
	"os"
	"strings"
	"testing"
)

// The developer guide shows the examples verbatim; they are built and
// tested here, so the code in the docs compiles.
func TestDocsShowTheExamples(t *testing.T) {
	doc, err := os.ReadFile("../../../apps/docs/content/2.developer-guide/09.plugins.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"../../examples/plugins/peerlist/main.go", "../../../packages/plugin-sdk/examples/hook/index.ts"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc), "\n"+string(src)+"```") {
			t.Errorf("9.plugins.md doesn't show %s as it is; paste it again", f)
		}
	}
}
