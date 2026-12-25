package manifest

import "testing"

func TestNames(t *testing.T) {
	files := []File{{Path: "trip/a.jpg", Type: "file"}, {Path: "trip/b.jpg", Type: "file"}, {Path: "trip/old", Type: "dir"}, {Path: "note.txt", Type: "file"}}
	n := Names{"trip": "Holiday", "trip/a.jpg": "beach.jpg"}
	if err := n.Check(files); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{"trip/a.jpg": "Holiday/beach.jpg", "trip/b.jpg": "Holiday/b.jpg", "trip/old": "Holiday/old", "note.txt": "note.txt", "tripod/a.jpg": "tripod/a.jpg"} {
		if got := n.Apply(from); got != to {
			t.Errorf("%s: %s, want %s", from, got, to)
		}
	}
	if err := (Names{"trip/a.jpg": "b.jpg", "trip/b.jpg": "a.jpg"}).Check(files); err != nil {
		t.Errorf("swapping two names: %v", err)
	}
	for what, n := range map[string]Names{
		"up":              {"trip": ".."},
		"here":            {"trip": "."},
		"a path":          {"trip": "a/b"},
		"backslash":       {"trip": `a\b`},
		"empty":           {"trip": ""},
		"a drive":         {"trip": "c:"},
		"control":         {"trip": "a\nb"},
		"partial data":    {"trip": ".Halyard-Part"},
		"two the same":    {"trip/a.jpg": "b.jpg"},
		"same but case":   {"trip/a.jpg": "B.JPG"},
		"file for folder": {"note.txt": "trip"},
		"folder for file": {"trip": "note.txt"},
	} {
		if n.Check(files) == nil {
			t.Errorf("%s was allowed", what)
		}
	}
	// What the sender named alike stays as it was.
	if err := (Names{"x": "y"}).Check([]File{{Path: "x", Type: "file"}, {Path: "a", Type: "file"}, {Path: "A", Type: "file"}}); err != nil {
		t.Error(err)
	}
}
