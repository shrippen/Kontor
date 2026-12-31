package repos_test

import (
	"reflect"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// adder stores changes of the title "A" in a state.
type adder struct {
	t     *testing.T
	steps []model.Step
}

func (a adder) add(log *repos.Changes, kind model.ChangeKind, folder string, state model.ChangeState, undoes int64) model.Change {
	a.t.Helper()
	c := model.Change{Kind: kind, Origin: model.OriginOwner, Title: "A", Folder: folder, State: state, Undoes: undoes, Steps: a.steps}
	var err error
	if c.ID, err = log.Add(c); err != nil {
		a.t.Fatal(err)
	}
	return c
}

// want compares what a query found; it takes the query's results after
// what is wanted.
func want[T any](t *testing.T, what string, want T) func(T, error) {
	return func(got T, err error) {
		t.Helper()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v %v, want %v", what, got, err, want)
		}
	}
}

// wantBusy is want for a change and its state.
func wantBusy(t *testing.T, what string, want int64) func(int64, model.ChangeState, error) {
	return func(got int64, _ model.ChangeState, err error) {
		t.Helper()
		if err != nil || got != want {
			t.Errorf("%s: change %d %v, want %d", what, got, err, want)
		}
	}
}

// What is found by a library folder or a state is of the asked library
// only: "A/One" is another folder in each.
func TestChangesOfLibrary(t *testing.T) {
	music := repos.NewChanges(testkit.Database(t))
	books := music.Of("books")
	const folder = "A/One"
	a := adder{t: t}
	first := a.add(music, model.ChangeImport, folder, model.StateApplied, 0)
	edit := a.add(music, model.ChangeEdit, folder, model.StatePlanned, 0)
	running := a.add(books, model.ChangeImport, folder, model.StateRunning, 0)
	applied := a.add(books, model.ChangeImport, folder, model.StateApplied, 0)

	wantBusy(t, "music busy", 0)(music.FolderBusy(folder))
	wantBusy(t, "books busy", running.ID)(books.FolderBusy(folder))
	want(t, "music planned edit", edit.ID)(music.PlannedEdit(folder))
	want(t, "books planned edit", int64(0))(books.PlannedEdit(folder))
	want(t, "music of the folder", []int64{first.ID})(music.OfFolder(folder))
	want(t, "books of the folder", []int64{applied.ID, running.ID})(books.OfFolder(folder))
	want(t, "music unfinished", []int64(nil))(music.Unfinished())
	want(t, "books unfinished", []int64{running.ID})(books.Unfinished())
	want(t, "later than the album", int64(0))(music.Later(first))

	// The history is one for all.
	want(t, "history", []int64{applied.ID, running.ID, first.ID})(newest(music.Batches(model.ChangeFilter{}, 9, 0)))
	for id, library := range map[int64]string{first.ID: model.MusicLibrary, applied.ID: "books"} {
		if got, err := music.Get(id); err != nil || got.Library != library {
			t.Errorf("change %d is of %q %v, want %q", id, got.Library, err, library)
		}
	}
}

// The inbox is one for all: what a change of one library did to a folder
// there counts in each.
func TestInboxOfAll(t *testing.T) {
	music := repos.NewChanges(testkit.Database(t))
	books := music.Of("books")
	const folder = "auto/x"
	a := adder{t: t, steps: []model.Step{{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}, To: model.Place{Root: model.RootTrash, Rel: "t/1.flac"}}}}
	set := func(c model.Change, state model.ChangeState) {
		t.Helper()
		if err := books.SetState(c.ID, state, ""); err != nil {
			t.Fatal(err)
		}
	}

	mine := a.add(music, model.ChangeShelve, folder, model.StatePlanned, 0)
	book := a.add(books, model.ChangeImport, "A/One", model.StatePlanned, 0)
	// A plan is for the library that made it.
	want(t, "music planned", int64(0))(music.Planned(folder))
	want(t, "books planned", book.ID)(books.Planned(folder))

	set(book, model.StateStuck)
	wantBusy(t, "tried", book.ID)(music.Tried(folder))
	want(t, "tried states", map[string]model.ChangeState{folder: model.StateStuck})(music.TriedStates([]string{folder}))
	wantBusy(t, "inbox busy", book.ID)(music.InboxBusy(mine))
	wantBusy(t, "inbox busy with its own", 0)(books.InboxBusy(book))
	set(book, model.StateApplied)
	wantBusy(t, "inbox busy after its end", 0)(music.InboxBusy(mine))

	// A shelve's folder is one of the inbox, and so is that of its undo.
	shelve := a.add(books, model.ChangeShelve, folder, model.StateStuck, 0)
	wantBusy(t, "shelve", shelve.ID)(music.FolderBusy(folder))
	set(shelve, model.StateApplied)
	want(t, "later", shelve.ID)(music.Later(mine))
	undo := a.add(books, model.ChangeUndo, folder, model.StateRunning, shelve.ID)
	wantBusy(t, "undo of the shelve", undo.ID)(music.FolderBusy(folder))
}

// newest are the numbers batches are listed by.
func newest(batches []model.BatchSum, err error) (ids []int64, _ error) {
	for _, b := range batches {
		ids = append(ids, b.Newest)
	}
	return ids, err
}
