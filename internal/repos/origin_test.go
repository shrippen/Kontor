package repos_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The import of an album is found by its folder through moves, not one that
// was undone, removed or gone to another place (#291).
func TestImportOf(t *testing.T) {
	log := repos.NewChanges(testkit.Database(t))
	add := func(change model.Change) int64 {
		t.Helper()
		if change.State == "" {
			change.State = model.StateApplied
		}
		id, err := log.Add(change)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	want := func(folder string, id int64) {
		t.Helper()
		if got, err := log.ImportOf(folder); err != nil || got != id {
			t.Errorf("%s: change %d %v, want %d", folder, got, err, id)
		}
	}
	move := func(from, to string) int64 {
		return add(model.Change{Kind: model.ChangeMove, Folder: to, Replaces: from, Steps: []model.Step{{Kind: model.StepMove,
			From: model.Place{Root: model.RootLibrary, Rel: from + "/1.flac"}, To: model.Place{Root: model.RootLibrary, Rel: to + "/1.flac"}}}})
	}

	first := add(model.Change{Kind: model.ChangeImport, Folder: "A/One"})
	want("A/One", first)
	want("A/Other", 0)

	move("A/One", "B/One")
	want("B/One", first)
	want("A/One", 0) // whatever lies there now was not imported

	back := move("B/One", "A/One")
	want("A/One", first)
	if err := log.SetState(back, model.StateUndone, ""); err != nil {
		t.Fatal(err)
	}
	want("B/One", first)

	better := add(model.Change{Kind: model.ChangeImport, Folder: "B/New", Replaces: "B/One"})
	want("B/New", better)
	want("B/One", 0)
	if err := log.SetState(better, model.StateUndone, ""); err != nil {
		t.Fatal(err)
	}
	want("B/One", first)

	add(model.Change{Kind: model.ChangeRemove, Folder: "B/One"})
	want("B/One", 0)

	planned := add(model.Change{Kind: model.ChangeImport, Folder: "C/One", State: model.StatePlanned})
	want("C/One", 0)
	if report, err := log.Report(planned); err != nil || report != nil {
		t.Errorf("a report nobody made: %+v %v", report, err)
	}
}
