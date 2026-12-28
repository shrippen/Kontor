package repos_test

import (
	"database/sql"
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

// history adds changes in the order of their numbers; applied gives the order
// in which they were carried out, with a clock that runs backwards.
type past struct {
	t   *testing.T
	d   *sql.DB
	log *repos.Changes
	at  int64
}

func (h *past) add(kind model.ChangeKind, from, to string) int64 {
	h.t.Helper()
	change := model.Change{Kind: kind, Folder: to, Replaces: from, State: model.StatePlanned}
	if kind == model.ChangeMove {
		change.Steps = []model.Step{{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: from + "/1.flac"},
			To: model.Place{Root: model.RootLibrary, Rel: to + "/1.flac"}}}
	}
	id, err := h.log.Add(change)
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *past) applied(ids ...int64) {
	h.t.Helper()
	for _, id := range ids {
		if err := h.log.SetState(id, model.StateApplied, ""); err != nil {
			h.t.Fatal(err)
		}
		h.at++
		if _, err := h.d.Exec("UPDATE changes SET ended = ? WHERE id = ?", 1000-h.at, id); err != nil {
			h.t.Fatal(err)
		}
	}
}

func pastOf(t *testing.T) *past {
	d := testkit.Database(t)
	return &past{t: t, d: d, log: repos.NewChanges(d)}
}

// The newest change is the one carried out last, not the one previewed last.
func TestImportOfByExecution(t *testing.T) {
	h := pastOf(t)
	first := h.add(model.ChangeImport, "", "A/One")
	h.applied(first)
	second := h.add(model.ChangeImport, "", "A/One")
	move := h.add(model.ChangeMove, "A/One", "B/One")
	h.applied(move, second)

	for folder, want := range map[string]int64{"A/One": second, "B/One": first} {
		if got, err := h.log.ImportOf(folder); err != nil || got != want {
			t.Errorf("%s: %d %v, want %d", folder, got, err, want)
		}
	}
}

// An edit of an album that lay in the folder before tells nothing of the one there.
func TestEditedSince(t *testing.T) {
	h := pastOf(t)
	ours := h.add(model.ChangeImport, "", "C/One")
	other := h.add(model.ChangeImport, "", "A/One")
	edit := h.add(model.ChangeEdit, "", "A/One")
	away := h.add(model.ChangeMove, "A/One", "B/One")
	here := h.add(model.ChangeMove, "C/One", "A/One")
	h.applied(ours, other, edit, away, here)
	edited := func(folder string, want bool) {
		t.Helper()
		id, err := h.log.ImportOf(folder)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := h.log.EditedSince(folder, id); err != nil || got != want {
			t.Errorf("%s: edited %v %v, want %v", folder, got, err, want)
		}
	}
	edited("A/One", false)
	edited("B/One", true)

	// An edit where the album came in still counts after its move.
	back := h.add(model.ChangeMove, "A/One", "C/One")
	mine := h.add(model.ChangeEdit, "", "C/One")
	again := h.add(model.ChangeMove, "C/One", "D/One")
	h.applied(back, mine, again)
	edited("D/One", true)
}
