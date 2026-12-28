package change_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// binary is content that is no text: a NUL and bytes that are no UTF-8.
const binary = "\x89PNG\r\n\x1a\n\x00\x00\xff\xfe\x00end"

// The copies, the written cover and the originals leaving the inbox.
const allCovered = 2*tracks + 1

const coverPath = "Artist/[2018] Album/cover.png"

// coverWorld stores an import that writes a cover taken out of the tracks.
func coverWorld(t *testing.T) (world, model.Change) {
	t.Helper()
	w := newWorld(t)
	planned := w.imported(t, ".flac", "new", "Artist/[2018] Album", false, model.ImagesDrop)
	place := model.Place{Root: model.RootLibrary, Rel: coverPath}
	planned.Steps = append(planned.Steps, model.Step{Kind: model.StepWrite, From: place, To: place,
		FromSum: model.ContentSum(binary), Content: binary})
	stored, err := w.good().Preview(planned, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return w, stored
}

func (w world) cover(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(w.folders[model.RootLibrary], coverPath))
	if err != nil {
		t.Error(err)
	}
	return string(data)
}

// Bytes go through the log unchanged, the log knows their hash, and undo
// gives back the tree. Once written, the log keeps the hash alone.
func TestBinaryWrite(t *testing.T) {
	w, planned := coverWorld(t)
	library := w.library(t)
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.cover(t); got != binary {
		t.Errorf("cover %q", got)
	}
	done, err := repos.NewChanges(w.db).Full(planned.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := done.Steps[len(done.Steps)-1] // appended after the originals left
	if last.Content != "" || last.ToSum != model.ContentSum(binary) {
		t.Errorf("step: %q, sum %s", last.Content, last.ToSum)
	}

	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
}

// A preview whose cover the log gave up for a newer one is refused before any
// file is touched; the newer one goes in.
func TestSupersededPreview(t *testing.T) {
	w, old := coverWorld(t)
	newer, err := w.good().Preview(old, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	before := w.snapshot(t)
	if err := w.good().Apply(old.ID); !errors.Is(err, change.ErrSuperseded) {
		t.Errorf("apply: %v", err)
	}
	if got := w.snapshot(t); !got.equal(before) || w.state(t, old.ID) != model.StatePlanned {
		t.Error("the refused preview left something")
	}
	if err := w.good().Apply(newer.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.cover(t); got != binary {
		t.Errorf("cover %q", got)
	}
}

func TestBinaryWriteFailure(t *testing.T) {
	for at := range allCovered {
		w, planned := coverWorld(t)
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

func TestBinaryWriteCrash(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range allCovered {
			w, planned := coverWorld(t)
			library := w.library(t)

			failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
			crash(t, func() { _ = w.service(failing).Apply(planned.ID) })

			if err := w.good().Repair(); err != nil {
				t.Fatalf("crash %d at %d: %v", how, at, err)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("crash %d at %d: state %s", how, at, state)
			}
			if got := w.cover(t); got != binary {
				t.Errorf("crash %d at %d: cover %q", how, at, got)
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
