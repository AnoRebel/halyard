package themes

import (
	"encoding/json"
	"testing"
)

func TestMerge(t *testing.T) {
	a, b := Open(t.TempDir()), Open(t.TempDir())
	def := json.RawMessage(`{"label":"Tide"}`)
	if _, err := a.Put("custom-tide", def, false); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		id   string
		data string
	}{{"tide", `{}`}, {"custom-x", `"not an object"`}, {"custom-y", `[1]`}} {
		if _, err := a.Put(bad.id, json.RawMessage(bad.data), false); err == nil {
			t.Errorf("Put(%s, %s) accepted", bad.id, bad.data)
		}
	}
	// a's theme reaches b; b answers with the merged doc, a takes it.
	_, da, _ := a.Get()
	db, changed, err := b.Merge(da, false)
	if err != nil || !changed || string(db.Themes["custom-tide"].Data) != string(def) {
		t.Fatalf("b after merge: %+v %v %v", db, changed, err)
	}
	if _, changed, _ := a.Merge(db, false); changed {
		t.Fatal("a changed by its own theme")
	}
	// An edit on b wins over a's older copy; a delete on a then wins over it.
	b.Put("custom-tide", json.RawMessage(`{"label":"Tide 2"}`), false)
	_, db, _ = b.Get()
	a.Merge(db, false)
	if _, da, _ = a.Get(); string(da.Themes["custom-tide"].Data) != `{"label":"Tide 2"}` {
		t.Fatalf("edit lost: %s", da.Themes["custom-tide"].Data)
	}
	a.Put("custom-tide", nil, true)
	_, da, _ = a.Get()
	db, _, _ = b.Merge(da, false)
	if !db.Themes["custom-tide"].Deleted {
		t.Fatal("deletion not carried")
	}
	// An old copy from a device that missed the delete doesn't bring it back.
	stale := Doc{Themes: map[string]Theme{"custom-tide": {Data: def, Updated: 1}}}
	if db, changed, _ := b.Merge(stale, false); changed || !db.Themes["custom-tide"].Deleted {
		t.Fatal("resurrected by a stale copy")
	}
	// Invalid themes from the other side are skipped.
	evil := Doc{Themes: map[string]Theme{"../x": {Data: def, Updated: 9e12}, "custom-big": {Data: make(json.RawMessage, MaxSize+1), Updated: 9e12}}}
	if _, changed, _ := b.Merge(evil, false); changed {
		t.Fatal("invalid theme accepted")
	}
	// The theme choice moves only when asked for.
	a.SetActive("custom-tide")
	_, da, _ = a.Get()
	if db, _, _ := b.Merge(da, false); db.Active != nil {
		t.Fatal("active merged without opting in")
	}
	if db, _, _ := b.Merge(da, true); db.Active == nil || db.Active.ID != "custom-tide" {
		t.Fatalf("active not merged: %+v", db.Active)
	}
	if b.SetActive("<style>") == nil {
		t.Fatal("bad active id accepted")
	}
	// Settings persist.
	a.SetSettings(Settings{Sync: true})
	if s, _, _ := Open(a.path[:len(a.path)-len("/themes.json")]).Get(); !s.Sync || s.SyncActive {
		t.Fatalf("settings %+v", s)
	}
}
