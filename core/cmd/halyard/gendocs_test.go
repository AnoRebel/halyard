package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	mango "github.com/muesli/mango-cobra"
	"github.com/muesli/roff"
	"github.com/spf13/cobra"
)

var manDate = regexp.MustCompile(`(?m)^(\.TH \S+ \d+ )"[0-9-]+"`)

var updateGolden = flag.Bool("update", false, "rewrite generated man pages, completions, and CLI reference")

// Generated files, relative to core/cmd/halyard.
const (
	manDir    = "../../man"
	complDir  = "../../completions"
	cliRefDir = "../../../apps/docs/content/3.cli-reference"
)

// commandPages lists runnable commands, with the runnable subcommands of
// command groups such as "drop".
func commandPages(root *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	for _, c := range root.Commands() {
		if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		if c.Runnable() {
			out = append(out, c)
		}
		out = append(out, commandPages(c)...)
	}
	return out
}

// pageName is the command's path without "halyard", e.g. "drop send".
func pageName(c *cobra.Command) string {
	return strings.TrimPrefix(c.CommandPath(), c.Root().Name()+" ")
}

// markdownPage renders one command for the docs site.
func markdownPage(c *cobra.Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\ntitle: halyard %s\ndescription: %s\n---\n\n", pageName(c), strconv.Quote(c.Short)) // a JSON string is valid YAML; a bare "a: b" would be a mapping
	fmt.Fprintf(&b, "%s\n\n## Usage\n\n```sh\n%s\n```\n\n", strings.TrimSpace(c.Long), c.UseLine())
	if c.Example != "" {
		fmt.Fprintf(&b, "## Examples\n\n```sh\n%s\n```\n\n", strings.TrimRight(c.Example, "\n"))
	}
	if f := c.NonInheritedFlags().FlagUsages(); f != "" {
		fmt.Fprintf(&b, "## Options\n\n```text\n%s```\n\n", f)
	}
	if f := c.InheritedFlags().FlagUsages(); f != "" {
		fmt.Fprintf(&b, "## Global options\n\n```text\n%s```\n", f)
	}
	return b.String()
}

func generated(t *testing.T) map[string]string {
	t.Helper()
	root := newRoot(&app{})
	root.InitDefaultCompletionCmd()
	files := map[string]string{}
	page, err := mango.NewManPage(1, root)
	if err != nil {
		t.Fatal(err)
	}
	// mango stamps today's date in the header; blank it so the file only
	// changes when the commands do.
	files[filepath.Join(manDir, "halyard.1")] = manDate.ReplaceAllString(page.Build(roff.NewDocument()), `$1""`)
	for name, gen := range map[string]func(*bytes.Buffer) error{
		"halyard.bash": func(w *bytes.Buffer) error { return root.GenBashCompletionV2(w, true) },
		"halyard.zsh":  func(w *bytes.Buffer) error { return root.GenZshCompletion(w) },
		"halyard.fish": func(w *bytes.Buffer) error { return root.GenFishCompletion(w, true) },
		"halyard.ps1":  func(w *bytes.Buffer) error { return root.GenPowerShellCompletionWithDesc(w) },
	} {
		var b bytes.Buffer
		if err := gen(&b); err != nil {
			t.Fatal(err)
		}
		files[filepath.Join(complDir, name)] = b.String()
	}
	files[filepath.Join(cliRefDir, ".navigation.yml")] = "title: CLI reference\nicon: i-lucide-terminal\n"
	for i, c := range commandPages(root) {
		files[filepath.Join(cliRefDir, fmt.Sprintf("%02d.%s.md", i+1, strings.ReplaceAll(pageName(c), " ", "-")))] = markdownPage(c)
	}
	return files
}

// TestGeneratedFilesFresh fails when man pages, completions, or the CLI
// reference differ from the command definitions. Regenerate with:
//
//	go test ./cmd/halyard -run TestGeneratedFilesFresh -update
func TestGeneratedFilesFresh(t *testing.T) {
	files := generated(t)
	if *updateGolden {
		os.RemoveAll(cliRefDir) // drop pages of removed commands
		for p, content := range files {
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	for p, want := range files {
		got, err := os.ReadFile(p)
		if err != nil || string(got) != want {
			t.Errorf("%s is stale; run: go test ./cmd/halyard -run TestGeneratedFilesFresh -update", p)
		}
	}
	ents, _ := os.ReadDir(cliRefDir)
	for _, e := range ents {
		if _, ok := files[filepath.Join(cliRefDir, e.Name())]; !ok {
			t.Errorf("%s has no command any more; run with -update", e.Name())
		}
	}
}

func TestEveryCommandHasHelpWithExample(t *testing.T) {
	root := newRoot(&app{})
	pages := commandPages(root)
	if len(pages) < 8 {
		t.Fatalf("only %d commands", len(pages))
	}
	for _, c := range pages {
		if c.Short == "" || c.Long == "" || c.Example == "" {
			t.Errorf("halyard %s: needs Short, Long, and Example", c.Name())
		}
	}
	for _, topic := range []string{"pairing", "encryption", "paths"} {
		out, _, code := runCLI(t, t.TempDir(), "help", topic)
		if code != 0 || len(out) < 100 {
			t.Errorf("halyard help %s: exit %d, %q", topic, code, out)
		}
	}
}
