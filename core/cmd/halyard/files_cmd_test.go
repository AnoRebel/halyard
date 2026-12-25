package main

import (
	"slices"
	"testing"

	"github.com/AnoRebel/halyard/core/pkg/engine"
	"github.com/AnoRebel/halyard/core/pkg/manifest"
	"github.com/AnoRebel/halyard/core/pkg/transfer"
	"github.com/AnoRebel/halyard/core/pkg/zipview"
)

func TestPick(t *testing.T) {
	files := []engine.SessionFile{
		{Index: 1, Path: "trip/notes.pdf"}, {Index: 2, Path: "trip/day 1/map.pdf"},
		{Index: 3, Path: "trip/photos.zip", Zip: true}, {Index: 4, Path: "trip/old.pdf", Saved: true}, {Index: 5, Path: "trip/x.txt"}}
	inZip := []zipview.Entry{{Index: 0, Path: "a.jpg"}, {Index: 1, Path: "2026/b.jpg", Locked: true}, {Index: 2, Path: "bill.pdf"}, {Index: 3, Path: "../c.pdf", Refused: "name"}}
	asked := 0
	try := func(patterns ...string) (transfer.Choice, error) {
		return pick(files, patterns, func(int) ([]zipview.Entry, error) { return inZip, nil }, func() (string, error) { asked++; return "pw", nil })
	}
	for _, c := range []struct {
		pattern string
		files   []int
		zip     []int
	}{
		{"*.pdf", []int{1, 2}, []int{2}},
		{"trip/*.pdf", []int{1}, nil},
		{"day 1", []int{2}, nil},
		{"trip/day 1/", []int{2}, nil},
		{"photos.zip", []int{3}, nil},
		{"trip/photos.zip/*.jpg", nil, []int{0}},
		{"trip", []int{1, 2, 3, 5}, nil},
		{"2026", nil, []int{1}},
		{"photos.zip/2026/*", nil, []int{1}},
	} {
		got, err := try(c.pattern)
		var zip []int
		if len(got.Zips) > 0 {
			zip = got.Zips[0].Entries
		}
		if err != nil || !slices.Equal(got.Files, c.files) || !slices.Equal(zip, c.zip) {
			t.Errorf("%s: %+v, %v", c.pattern, got, err)
		}
	}
	if asked != 2 {
		t.Errorf("asked for the password %d times, want once for each choice with the protected file", asked)
	}
	if _, err := try("*.doc"); err == nil {
		t.Error("no match is no error")
	}
	if checkPatterns([]string{"[a"}) == nil || checkPatterns([]string{""}) == nil {
		t.Error("took a broken pattern")
	}
}

func TestRenameFlags(t *testing.T) {
	for _, bad := range []string{"a", "=b", "a=", "a=../b", "a=b/c"} {
		if _, err := parseRenames([]string{bad}); err == nil {
			t.Errorf("took %q", bad)
		}
	}
	n, err := parseRenames([]string{"IMG_1.jpg=beach.jpg", "trip/x=1.txt=x.txt"})
	if err != nil {
		t.Fatal(err)
	}
	got := renames([]engine.SessionFile{{Path: "trip/IMG_1.jpg"}, {Path: "trip/x=1.txt"}}, n)
	if got.Apply("trip/IMG_1.jpg") != "trip/beach.jpg" || got.Apply("trip/x=1.txt") != "trip/x.txt" {
		t.Errorf("%v", got)
	}
	paths := []string{"/a/IMG_1.jpg", "/a/other"}
	if to, err := sendNames(paths, manifest.Names{"IMG_1.jpg": "beach.jpg"}); err != nil || to["/a/IMG_1.jpg"] != "beach.jpg" || len(to) != 1 {
		t.Errorf("%v, %v", to, err)
	}
	if _, err := sendNames(paths, manifest.Names{"nope": "x"}); err == nil {
		t.Error("renamed what isn't sent")
	}
}
