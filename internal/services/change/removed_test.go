package change_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// The album to remove: two discs, a file Kontor does not know and one in a
// subfolder.
var removedDiscs = []string{"Ann/Fog/CD1", "Ann/Fog/CD2"}

const removeSteps = 4

func (w world) removable(t *testing.T) model.Change {
	t.Helper()
	for name, content := range map[string]string{"notes.txt": "mine", "Scans/back.txt": "scan"} {
		path := w.path(model.Place{Root: model.RootLibrary, Rel: removedDiscs[0] + "/" + name})
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var folders []plan.Folder
	for _, disc := range removedDiscs {
		testkit.Audio(t, w.path(model.Place{Root: model.RootLibrary, Rel: disc + "/1.flac"}), model.Tags{"ALBUM": {"Fog"}, "TITLE": {disc}})
		w.catalogue(t, disc)
		folders = append(folders, plan.Folder{Path: disc, Held: w.held(t, disc)})
	}
	planned, err := plan.Remove("Fog", folders, replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	if planned, err = w.good().Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	if len(planned.Steps) != removeSteps {
		t.Fatalf("%d steps", len(planned.Steps))
	}
	return planned
}

// gone checks that no file of the album is left, in the library or catalogue.
func (w world) gone(t *testing.T) bool {
	t.Helper()
	left := 0
	for _, disc := range removedDiscs {
		if w.inCatalogue(t, disc) {
			return false
		}
		if _, err := os.Stat(w.path(model.Place{Root: model.RootLibrary, Rel: disc})); err == nil {
			left++
		}
	}
	return left == 0
}

func (w world) there(t *testing.T) bool {
	t.Helper()
	return w.inCatalogue(t, removedDiscs[0]) && w.inCatalogue(t, removedDiscs[1])
}

// All files of all discs go to the trash, and undo gives the same tree.
func TestRemoveAndUndo(t *testing.T) {
	w := newWorld(t)
	planned := w.removable(t)
	before := w.library(t)

	var told []string
	service := w.good()
	service.OnApplied(func(folders []string) { told = folders })
	if err := service.Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if !w.gone(t) || len(w.trash(t)) == 0 || len(told) < 2 {
		t.Errorf("not removed: %v, trash %v, told %v", w.library(t), w.trash(t), told)
	}

	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.library(t); !maps.Equal(got, before) || !w.there(t) {
		t.Errorf("after undo: %v", got)
	}
}

// A file that came since, or one in the place of an undo, is never taken along.
func TestRemoveRefusesNewFile(t *testing.T) {
	w := newWorld(t)
	planned := w.removable(t)
	late := w.path(model.Place{Root: model.RootLibrary, Rel: removedDiscs[1] + "/late.txt"})
	if err := os.WriteFile(late, []byte("late"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := w.library(t)
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("apply: %v", err)
	}
	if got := w.library(t); !maps.Equal(got, before) {
		t.Errorf("library differs: %v", got)
	}

	if err := os.Remove(late); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(late), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(late, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrOccupied) {
		t.Errorf("undo: %v", err)
	}
}

// A half written file of Kontor's stops a removal before its first step, and is
// named.
func TestRemoveNamesLeftover(t *testing.T) {
	w := newWorld(t)
	planned := w.removable(t)
	name := model.OwnPrefix + "left.flac"
	if err := os.WriteFile(w.path(model.Place{Root: model.RootLibrary, Rel: removedDiscs[1] + "/" + name}), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := w.library(t)

	err := w.service(w.failing(0, testkit.FailError, nil)).Apply(planned.ID)
	if !errors.Is(err, change.ErrChanged) || errors.Is(err, testkit.ErrFail) || !strings.Contains(err.Error(), name) {
		t.Errorf("apply: %v", err)
	}
	if got := w.library(t); !maps.Equal(got, before) {
		t.Errorf("library differs: %v", got)
	}
}

func TestRemoveErrorAtEveryStep(t *testing.T) {
	for at := range removeSteps {
		w := newWorld(t)
		planned := w.removable(t)
		before := w.library(t)

		if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("step %d: %v", at, err)
		}
		if got := w.library(t); w.state(t, planned.ID) != model.StateFailed || !maps.Equal(got, before) || !w.there(t) {
			t.Errorf("step %d: %s %v", at, w.state(t, planned.ID), got)
		}
	}
}

func TestRemoveCrashIsRepaired(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range removeSteps {
			w := newWorld(t)
			planned := w.removable(t)
			before := w.library(t)

			crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("crash %d at %d: %v", how, at, err)
			}
			if w.state(t, planned.ID) != model.StateApplied || !w.gone(t) {
				t.Errorf("crash %d at %d: %s %v", how, at, w.state(t, planned.ID), w.library(t))
			}
			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Errorf("crash %d at %d: undo: %v", how, at, err)
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("crash %d at %d: library differs: %v", how, at, got)
			}
		}
	}
}

func TestRemoveUndoFailsAndCrashes(t *testing.T) {
	for at := range removeSteps {
		for _, how := range []testkit.FailHow{testkit.FailError, testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
			w := newWorld(t)
			planned := w.removable(t)
			before := w.library(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}

			service := w.service(w.failing(at, how, nil))
			if how == testkit.FailError {
				if _, err := service.Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
					t.Errorf("step %d: undo: %v", at, err)
				}
				if !w.gone(t) {
					t.Errorf("step %d: failed undo left %v", at, w.library(t))
				}
				if _, err := w.good().Undo(planned.ID); err != nil {
					t.Errorf("step %d: second undo: %v", at, err)
				}
			} else {
				crash(t, func() { _, _ = service.Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Errorf("step %d, %d: repair: %v", at, how, err)
				}
			}
			if got := w.library(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateUndone || !w.there(t) {
				t.Errorf("step %d, %d: %s %v", at, how, w.state(t, planned.ID), got)
			}
		}
	}
}
