package change_test

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

// picturesIn counts the pictures embedded in a file.
func picturesIn(t *testing.T, path string) int {
	t.Helper()
	props, err := taglib.ReadProperties(path)
	if err != nil {
		t.Fatal(err)
	}
	return len(props.Images)
}

// tidyWorld stores an import that tidies, and checks the sources.
func tidyWorld(t *testing.T) (world, model.Change) {
	t.Helper()
	w := newWorld(t)
	return w, w.plannedTidy(t, ".flac", "new", "Artist/[2018] Album", true, model.ImagesDrop)
}

// libraryPictures counts the pictures of the library's tracks, and fails
// the test for one that has the comment.
func libraryPictures(t *testing.T, w world) (pictures, tracks int) {
	t.Helper()
	for i := 1; i <= tracks; i++ {
		path := filepath.Join(w.folders[model.RootLibrary], "Artist/[2018] Album", fmt.Sprintf("01.%02d.flac", i))
		pictures += picturesIn(t, path)
		tracks++
		if tags, err := taglib.ReadTags(path); err != nil || tags["COMMENT"] != nil {
			t.Errorf("%s: comment %v %v", path, tags["COMMENT"], err)
		}
	}
	return pictures, tracks
}

// The copies have no picture, the sources keep theirs, and undo gives back
// the tree it started from (E-18).
func TestTidyImportAndUndo(t *testing.T) {
	w, planned := tidyWorld(t)
	inbox, library := testkit.Tree(t, w.folders[model.RootInbox]), w.library(t)

	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := libraryPictures(t, w); got != 0 {
		t.Errorf("%d pictures in the library", got)
	}
	for _, step := range planned.Steps {
		if !plan.Clearing(step) || filepath.Ext(step.To.Rel) != ".flac" {
			continue
		}
		if got := picturesIn(t, w.path(step.To)); got != 2 {
			t.Errorf("%s has %d pictures", step.To, got)
		}
	}

	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
	if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
		t.Error("inbox differs after undo")
	}
}

// An error at any step takes everything back.
func TestTidyFailureTakesAllBack(t *testing.T) {
	for at := range 2*tracks + 2 {
		w, planned := tidyWorld(t)
		library := w.library(t)

		failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at}
		if err := w.service(failing).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("step %d: %v", at, err)
		}
		if got := w.library(t); !maps.Equal(got, library) {
			t.Errorf("step %d: library differs: %v", at, got)
		}
	}
}

// A crash before, during or after any step is repaired: no picture in the
// copies, nothing half written, and undo gives back the first tree.
func TestTidyCrashIsRepaired(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range 2*tracks + 2 {
			w, planned := tidyWorld(t)
			library := w.library(t)

			failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
			crash(t, func() { _ = w.service(failing).Apply(planned.ID) })

			if err := w.good().Repair(); err != nil {
				t.Fatalf("crash %d at %d: %v", how, at, err)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("crash %d at %d: state %s", how, at, state)
			}
			if got, _ := libraryPictures(t, w); got != 0 {
				t.Errorf("crash %d at %d: %d pictures in the library", how, at, got)
			}

			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Errorf("crash %d at %d: undo: %v", how, at, err)
			}
			if got := w.library(t); !maps.Equal(got, library) {
				t.Errorf("crash %d at %d: library differs after undo", how, at)
			}
		}
	}
}
