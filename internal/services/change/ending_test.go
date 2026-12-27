package change_test

import (
	"errors"
	"maps"
	"os"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// misnamedSteps is the number of files misnamed renames.
const misnamedSteps = 2

// misnamed lays two FLAC files called ".mp3" into an album, with their lyrics,
// and stores the change that corrects the endings.
func (w world) misnamed(t *testing.T) model.Change {
	t.Helper()
	var shifts []plan.Shift
	for _, name := range []string{"Ann/Fog/1", "Ann/Fog/2"} {
		real := w.path(model.Place{Root: model.RootLibrary, Rel: name + ".flac"})
		testkit.Audio(t, real, model.Tags{"TITLE": {name}})
		wrong := model.Place{Root: model.RootLibrary, Rel: name + ".mp3"}
		if err := os.Rename(real, w.path(wrong)); err != nil {
			t.Fatal(err)
		}
		w.put(t, name+".lrc", "words")
		shifts = append(shifts, plan.Shift{From: name + ".mp3", To: name + ".flac", Sum: w.sum(t, wrong)})
	}
	planned, err := plan.Relocate("Fog", "Ann/Fog", "Ann/Fog", shifts)
	if err != nil {
		t.Fatal(err)
	}
	if planned, err = w.good().Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	return planned
}

// Correcting endings renames only, and undo gives back the same tree.
func TestRenameAndUndo(t *testing.T) {
	w := newWorld(t)
	planned := w.misnamed(t)
	before := w.exact(t)
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	w.checkMoved(t, "rename", planned, before)

	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.exact(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// An error at any step of it, or of its undo, leaves all as before.
func TestRenameFails(t *testing.T) {
	for at := range misnamedSteps {
		w := newWorld(t)
		planned := w.misnamed(t)
		before := w.exact(t)
		if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("step %d: %v", at, err)
		}
		if got := w.exact(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateFailed {
			t.Errorf("step %d: %s %v", at, w.state(t, planned.ID), got)
		}

		w = newWorld(t)
		planned = w.misnamed(t)
		before = w.exact(t)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := w.service(w.failing(at, testkit.FailError, nil)).Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("step %d: undo: %v", at, err)
		}
		w.checkMoved(t, "failed undo", planned, before)
	}
}

// A crash before, during and after any step is repaired.
func TestRenameCrash(t *testing.T) {
	for _, dies := range crashes {
		for at := range misnamedSteps {
			w := newWorld(t)
			planned := w.misnamed(t)
			before := w.exact(t)

			crash(t, func() { _ = w.service(w.failing(at, dies, nil)).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("%d at %d: %v", dies, at, err)
			}
			w.checkMoved(t, "crash", planned, before)

			crash(t, func() { _, _ = w.service(w.failing(at, dies, nil)).Undo(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("%d at %d: undo: %v", dies, at, err)
			}
			if got := w.exact(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateUndone {
				t.Errorf("%d at %d: after undo: %s %v", dies, at, w.state(t, planned.ID), got)
			}
		}
	}
}

// TagLib would write the format of the name into a misnamed file.
func TestEditMisnamed(t *testing.T) {
	w := newWorld(t)
	planned := w.misnamed(t)
	step := planned.Steps[0]
	edit, err := plan.Edit("Fog", "Ann/Fog", []plan.Wish{{
		Track: model.Track{Place: step.From, Tags: model.Tags{"TITLE": {"old"}}},
		Sum:   step.FromSum, Tags: model.Tags{"TITLE": {"new"}},
	}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Preview(edit, model.OriginOwner); !errors.Is(err, change.ErrEnding) {
		t.Errorf("preview of an edit: %v", err)
	}
}

// hiding lays an M4A with an ID3v1 tag at its end, called ".mp3", into an
// album. A tag written into it would be put in front and spoil it.
func (w world) hiding(t *testing.T) (model.Track, string) {
	t.Helper()
	real := w.path(model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/1.m4a"})
	testkit.Audio(t, real, model.Tags{"TITLE": {"old"}})
	data, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	v1 := make([]byte, 128)
	copy(v1, "TAGOld")
	place := model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/1.mp3"}
	if err := errors.Join(os.Remove(real), os.WriteFile(w.path(place), append(data, v1...), 0o644)); err != nil {
		t.Fatal(err)
	}
	return model.Track{Place: place, Tags: model.Tags{"TITLE": {"old"}}}, w.sum(t, place)
}

// No tags and no pictures are written into it, and the preview says so.
func TestWriteKeptName(t *testing.T) {
	w := newWorld(t)
	track, sum := w.hiding(t)
	before := w.exact(t)

	edit, err := plan.Edit("Fog", "Ann/Fog", []plan.Wish{{Track: track, Sum: sum, Tags: model.Tags{"TITLE": {"new"}}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	kept := new(change.KeptError)
	if _, err := w.good().Preview(edit, model.OriginOwner); !errors.As(err, &kept) || errors.Is(err, change.ErrEnding) {
		t.Errorf("preview of an edit: %v", err)
	}
	if got := w.exact(t); !maps.Equal(got, before) {
		t.Errorf("files changed: %v", got)
	}
}

// A preview from before is refused before anything begins: the folder stays
// free for a new one.
func TestApplyKeptName(t *testing.T) {
	w := newWorld(t)
	for name, step := range map[string]func() model.Step{
		"hidden": func() model.Step {
			track, sum := w.hiding(t)
			return model.Step{Kind: model.StepCopy, From: track.Place, FromSum: sum,
				To: model.Place{Root: model.RootLibrary, Rel: "Bo/1.mp3"}}
		},
		"renamable": func() model.Step {
			planned := w.misnamed(t)
			return model.Step{Kind: model.StepCopy, From: planned.Steps[0].From, FromSum: planned.Steps[0].FromSum,
				To: model.Place{Root: model.RootLibrary, Rel: "Bo/2.mp3"}}
		},
	} {
		old := step()
		old.After = model.Tags{"TITLE": {"new"}}
		id, err := repos.NewChanges(w.db).Add(model.Change{Kind: model.ChangeImport, Title: "Fog", Folder: "Bo",
			Library: model.MusicLibrary, State: model.StatePlanned, Steps: []model.Step{old}, Created: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		before := w.exact(t)

		err = w.good().Apply(id)
		kept, ending := new(change.KeptError), new(change.EndingError)
		if name == "hidden" && !errors.As(err, &kept) || name == "renamable" && (!errors.As(err, &ending) || ending.File != "1.mp3") {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.exact(t); w.state(t, id) != model.StatePlanned || !maps.Equal(got, before) {
			t.Errorf("%s: %s", name, w.state(t, id))
		}
	}
}
