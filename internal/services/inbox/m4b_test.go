package inbox

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
)

// A folder with an m4b beside other music, searched before Kontor read
// m4b, is searched once more, though none of its files changed: until then
// the m4b was no track, and not checked. Others are left alone.
func TestSearchBeforeM4B(t *testing.T) {
	w := newMix(t)
	abs := filepath.Join(w.folders[model.RootInbox], mix, "03.m4b")
	w.audio(t, "03.m4b", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Three"}})
	whole, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, whole[:len(whole)-100], 0o644); err != nil {
		t.Fatal(err)
	}
	first := w.search(t)[mix]
	if len(first.Damaged) != 1 {
		t.Fatalf("a fresh search: %+v", first.Damaged)
	}

	// As the old version left it.
	if _, err := w.db.Exec(`UPDATE matches SET damaged = '[]', before_m4b = 1`); err != nil {
		t.Fatal(err)
	}
	found := w.search(t)[mix]
	if len(found.Damaged) != 1 || found.BeforeM4B {
		t.Errorf("searched again: %+v", found)
	}
	if again := w.search(t)[mix]; !again.Searched.Equal(found.Searched) {
		t.Error("searched a third time")
	}
}

// What an import left behind waits for the owner until its folder is
// written to again: it is not searched anew for its m4b.
func TestLeftBeforeM4B(t *testing.T) {
	w := newMix(t)
	w.audio(t, "03.m4b", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Three"}})
	w.search(t)
	if _, err := w.db.Exec("UPDATE matches SET problem_kind = ?, before_m4b = 1", model.ProblemLeft); err != nil {
		t.Fatal(err)
	}
	if found := w.search(t)[mix]; found.Problem.Kind != model.ProblemLeft {
		t.Errorf("problem %q", found.Problem)
	}
}
