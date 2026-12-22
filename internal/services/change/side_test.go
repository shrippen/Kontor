package change_test

import (
	"errors"
	"maps"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A side file is a step like a track: an error at it takes all back, a
// crash before, during or after its copy is repaired, and undo leaves the
// library as it was.
func TestSideFileSteps(t *testing.T) {
	// The copies; after them the originals leave the inbox.
	const steps = tracks + 1

	w := newWorld(t)
	planned := w.plannedWith(t, ".flac", "new", "Artist/[2018] Album", true)
	library := w.library(t)
	failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: tracks}
	if err := w.service(failing).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
		t.Errorf("error at the side file: %v", err)
	}
	if got := w.library(t); !maps.Equal(got, library) || w.state(t, planned.ID) != model.StateFailed {
		t.Errorf("not taken back: %v", got)
	}

	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		w := newWorld(t)
		planned := w.plannedWith(t, ".flac", "new", "Artist/[2018] Album", true)
		library := w.library(t)

		failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: tracks, How: how}
		crash(t, func() { _ = w.service(failing).Apply(planned.ID) })
		if err := w.good().Repair(); err != nil {
			t.Fatalf("crash %d: %v", how, err)
		}
		if state := w.state(t, planned.ID); state != model.StateApplied {
			t.Errorf("crash %d: state %s", how, state)
		}
		// Library, artist, album, the tracks and the cover.
		if got := w.library(t); len(got) != 3+steps {
			t.Errorf("crash %d: %v", how, got)
		}

		if _, err := w.good().Undo(planned.ID); err != nil {
			t.Errorf("crash %d: undo: %v", how, err)
		}
		if got := w.library(t); !maps.Equal(got, library) {
			t.Errorf("crash %d: library differs after undo", how)
		}
	}
}
