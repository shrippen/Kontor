package change_test

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// forget sets the log of a change back to its begin, as an older copy of the
// database has it once it is put back.
func (w world) forget(t *testing.T, id int64) {
	t.Helper()
	for _, query := range []string{"UPDATE steps SET to_sum = '' WHERE change_id = ?1", "UPDATE changes SET state = 'stuck', note = '" + model.NoteRestored + "' WHERE id = ?1"} {
		if _, err := w.db.Exec(query, id); err != nil {
			t.Fatal(err)
		}
	}
}

// How a change ended that a restored copy knows only the begin of, the files
// tell, and the repair moves none of them (A-04).
func TestRestoredChange(t *testing.T) {
	for name, c := range map[string]struct {
		since func(t *testing.T, w world, id int64)
		want  model.ChangeState
	}{
		"ended": {func(t *testing.T, w world, id int64) { w.apply(t, id) }, model.StateApplied},
		"taken back": {func(t *testing.T, w world, id int64) {
			w.apply(t, id)
			w.undo(t, id)
		}, model.StateFailed},
		"a title written since": {func(t *testing.T, w world, id int64) {
			w.apply(t, id)
			testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], "Artist/[2018] Album/01.02.flac"), model.Tags{"TITLE": {"Mine"}})
		}, model.StateApplied},
		"a title gone since": {func(t *testing.T, w world, id int64) {
			w.apply(t, id)
			if err := os.Remove(filepath.Join(w.folders[model.RootLibrary], "Artist/[2018] Album/01.02.flac")); err != nil {
				t.Fatal(err)
			}
		}, model.StateApplied},
		"never begun": {func(*testing.T, world, int64) {}, model.StateFailed},
		"half done": {func(t *testing.T, w world, id int64) {
			crash(t, func() { _ = w.service(w.failing(2, testkit.FailCrashBefore, nil)).Apply(id) })
		}, model.StateStuck},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			planned := w.planned(t, ".flac")
			c.since(t, w, planned.ID)
			w.forget(t, planned.ID)
			root := filepath.Dir(w.folders[model.RootLibrary])
			before := testkit.Tree(t, root)

			if err := w.good().Repair(); err != nil {
				t.Fatal(err)
			}
			if after := testkit.Tree(t, root); !maps.Equal(after, before) {
				t.Errorf("the repair moved files:\n%v\n%v", before, after)
			}
			if got := w.state(t, planned.ID); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
		})
	}
}

// One that ended can be taken back as ever; of one half done all that may go
// back is told before.
func TestRestoredChangeUndo(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	before := testkit.Tree(t, w.folders[model.RootInbox])
	w.apply(t, planned.ID)
	w.forget(t, planned.ID)
	if err := w.good().Repair(); err != nil {
		t.Fatal(err)
	}
	w.undo(t, planned.ID)
	if after := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(after, before) {
		t.Errorf("taken back: %v, want %v", after, before)
	}

	half := model.Change{State: model.StateStuck, Note: model.NoteRestored, Steps: make([]model.Step, 3)}
	if got := len(change.Reached(half)); got != 3 {
		t.Errorf("tells %d steps, want 3", got)
	}
}

// An edit puts a new file in the place of the old: that is there twice, and
// still the edit is known as done, or as taken back.
func TestRestoredEdit(t *testing.T) {
	for name, takenBack := range map[string]bool{"ended": false, "taken back": true} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			id := w.edited(t, ".flac").ID
			w.apply(t, id)
			want := model.StateApplied
			if takenBack {
				w.undo(t, id)
				want = model.StateFailed
			}
			w.forget(t, id)
			if err := w.good().Repair(); err != nil {
				t.Fatal(err)
			}
			if got := w.state(t, id); got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
}

func (w world) apply(t *testing.T, id int64) {
	t.Helper()
	if err := w.good().Apply(id); err != nil {
		t.Fatal(err)
	}
}

func (w world) undo(t *testing.T, id int64) {
	t.Helper()
	if _, err := w.good().Undo(id); err != nil {
		t.Fatal(err)
	}
}

// What a change made may have gone elsewhere since, with its folder: it ended all
// the same, and nothing is taken back for that.
func TestRestoredMovedSince(t *testing.T) {
	music := func(plan func(world, *testing.T) model.Change) func(*testing.T) (world, model.Change) {
		return func(t *testing.T) (world, model.Change) {
			w := newWorld(t)
			return w, plan(w, t)
		}
	}
	for name, c := range map[string]struct {
		folder string
		made   func(t *testing.T) (world, model.Change)
	}{
		"an edit":             {editFolder, music(func(w world, t *testing.T) model.Change { return w.edited(t, ".flac") })},
		"an import with text": {writtenFolder, music(world.plannedWrite)},
		"a book": {bookFolder, func(t *testing.T) (world, model.Change) {
			w := newShelf(t)
			return w, w.plannedBook(t, readyBook)
		}},
		"a text": {bookFolder, func(t *testing.T) (world, model.Change) {
			w := newShelf(t)
			return w, w.rewriting(t)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w, planned := c.made(t)
			w.apply(t, planned.ID)
			w.moved(t, c.folder, "Elsewhere")
			w.forget(t, planned.ID)
			before := w.snapshot(t)

			if err := w.good().Repair(); err != nil {
				t.Fatal(err)
			}
			if got := w.state(t, planned.ID); got != model.StateApplied {
				t.Errorf("%s, want applied", got)
			}
			if _, err := w.good().Undo(planned.ID); err == nil {
				t.Error("taken back")
			}
			if !w.snapshot(t).equal(before) {
				t.Error("files moved")
			}
		})
	}
}

// An edit that broke off stays for the owner, wherever it did.
func TestRestoredEditHalf(t *testing.T) {
	for at := 1; at < editSteps; at++ {
		w := newWorld(t)
		planned := w.edited(t, ".flac")
		crash(t, func() { _ = w.service(w.failing(at, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
		w.forget(t, planned.ID)
		if err := w.good().Repair(); err != nil {
			t.Fatal(err)
		}
		if got := w.state(t, planned.ID); got != model.StateStuck {
			t.Errorf("at %d: %s, want stuck", at, got)
		}
	}
}

// What a step left half written goes, as after any crash.
func TestRestoredLeavesNoHalf(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	before := w.snapshot(t)
	crash(t, func() { _ = w.service(w.failing(0, testkit.FailCrashHalf, nil)).Apply(planned.ID) })
	w.forget(t, planned.ID)
	if err := w.good().Repair(); err != nil {
		t.Fatal(err)
	}
	if got := w.state(t, planned.ID); got != model.StateFailed || !w.snapshot(t).equal(before) {
		t.Errorf("%s, %v", got, w.library(t))
	}
}
