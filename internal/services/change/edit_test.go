package change_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const (
	editFolder = "Ann/Fog"
	editTracks = 2
	// editSteps are a move and a copy for each track.
	editSteps = 2 * editTracks
)

// newGenres are what an edit writes; WMA holds one value only.
func newGenres(ext string) []string {
	if ext == ".wma" {
		return []string{"Jazz"}
	}
	return []string{"Jazz", "Folk"}
}

var allCrashes = []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter}

// edited plans another genre and no label for an album of the library, next
// to a file and a track the edit does not touch.
func (w world) edited(t *testing.T, ext string) model.Change {
	t.Helper()
	dir := filepath.Join(w.folders[model.RootLibrary], editFolder)
	for i := 1; i <= editTracks; i++ {
		testkit.Audio(t, filepath.Join(dir, fmt.Sprintf("%d%s", i, ext)), model.Tags{"ALBUM": {"Fog"}, "GENRE": {"Pop"}, "LABEL": {"Old"}})
	}
	testkit.Audio(t, filepath.Join(dir, "9"+ext), model.Tags{"ALBUM": {"Fog"}, "GENRE": newGenres(ext)})
	if err := os.WriteFile(filepath.Join(dir, "cover.jpg"), []byte("picture"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.catalogue(t, editFolder)

	found, err := scan.Here(w.folders, model.Place{Root: model.RootLibrary, Rel: editFolder})
	if err != nil {
		t.Fatal(err)
	}
	var wishes []plan.Wish
	for _, track := range found.Tracks {
		wishes = append(wishes, plan.Wish{Track: track, Sum: w.sum(t, track.Place), Tags: model.Tags{"GENRE": newGenres(ext), "LABEL": nil}})
	}
	c, err := plan.Edit("Fog – Ann", editFolder, wishes, replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Steps) != editSteps {
		t.Fatalf("%d steps, want %d: a track is like that already", len(c.Steps), editSteps)
	}
	planned, err := w.good().Preview(c, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// The new tags are in the files and the catalogue; undo gives the files
// back byte for byte.
func TestEditAndUndo(t *testing.T) {
	for _, ext := range testkit.Formats {
		t.Run(ext, func(t *testing.T) {
			w := newWorld(t)
			planned := w.edited(t, ext)
			before := w.library(t)

			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			for i := 1; i <= editTracks; i++ {
				tags, err := taglib.ReadTags(filepath.Join(w.folders[model.RootLibrary], editFolder, fmt.Sprintf("%d%s", i, ext)))
				if err != nil || !slices.Equal(tags["GENRE"], newGenres(ext)) || len(tags["LABEL"]) != 0 || fmt.Sprint(tags["ALBUM"]) != "[Fog]" {
					t.Errorf("track %d: %v %v", i, tags, err)
				}
			}
			if !w.inCatalogue(t, editFolder) {
				t.Error("not in the catalogue")
			}

			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Fatal(err)
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("library differs after undo: %v", got)
			}
		})
	}
}

func TestEditErrorAtEveryStep(t *testing.T) {
	for at := range editSteps {
		w := newWorld(t)
		planned := w.edited(t, ".flac")
		before := w.library(t)

		if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("step %d: %v", at, err)
		}
		if state := w.state(t, planned.ID); state != model.StateFailed {
			t.Errorf("step %d: state %s", at, state)
		}
		if got := w.library(t); !maps.Equal(got, before) {
			t.Errorf("step %d: library differs: %v", at, got)
		}
	}
}

func TestEditCrashIsRepaired(t *testing.T) {
	clean := newWorld(t)
	if err := clean.good().Apply(clean.edited(t, ".flac").ID); err != nil {
		t.Fatal(err)
	}
	want, wantTrash := below(clean.library(t), clean.folders[model.RootLibrary]), clean.trash(t)

	for _, how := range allCrashes {
		for at := range editSteps {
			w := newWorld(t)
			planned := w.edited(t, ".flac")
			before := w.library(t)

			crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("crash %d at %d: %v", how, at, err)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("crash %d at %d: state %s", how, at, state)
			}
			if got := below(w.library(t), w.folders[model.RootLibrary]); !maps.Equal(got, want) {
				t.Errorf("crash %d at %d: library differs: %v", how, at, got)
			}
			if got := w.trash(t); !maps.Equal(got, wantTrash) {
				t.Errorf("crash %d at %d: trash differs: %v", how, at, got)
			}

			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Errorf("crash %d at %d: undo: %v", how, at, err)
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("crash %d at %d: library differs after undo", how, at)
			}
		}
	}
}

func TestEditUndoFailsAndCrashes(t *testing.T) {
	for _, how := range append([]testkit.FailHow{testkit.FailError}, allCrashes...) {
		for at := range editSteps {
			w := newWorld(t)
			planned := w.edited(t, ".flac")
			before := w.library(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			full := w.library(t)

			service := w.service(w.failing(at, how, nil))
			if how == testkit.FailError {
				if _, err := service.Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
					t.Errorf("step %d: undo: %v", at, err)
				}
				if got := w.library(t); !maps.Equal(got, full) {
					t.Errorf("step %d: failed undo left %v", at, got)
				}
				if _, err := w.good().Undo(planned.ID); err != nil {
					t.Errorf("step %d: second undo: %v", at, err)
				}
			} else {
				crash(t, func() { _, _ = service.Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Errorf("crash %d at %d: repair: %v", how, at, err)
				}
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("%d at %d: library differs: %v", how, at, got)
			}
			if state := w.state(t, planned.ID); state != model.StateUndone {
				t.Errorf("%d at %d: state %s", how, at, state)
			}
		}
	}
}

// Nothing is done once a file is not the one of the preview, while the
// switch is on, or without the original for the undo.
func TestEditRefuses(t *testing.T) {
	w := newWorld(t)
	planned := w.edited(t, ".flac")
	if err := w.service(apply.New(w.folders, apply.ReadOnly)).Apply(planned.ID); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("read-only: %v", err)
	}

	last := w.path(planned.Steps[editSteps-2].From)
	whole, err := os.ReadFile(last)
	if err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, last, model.Tags{"ALBUM": {"mine"}})
	before := w.library(t)
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("edited since: %v", err)
	}
	if got := w.library(t); !maps.Equal(got, before) {
		t.Error("library changed")
	}

	if err := os.WriteFile(last, whole, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(w.path(planned.Steps[0].To)); err != nil {
		t.Fatal(err)
	}
	full := w.library(t)
	if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrNoOriginal) {
		t.Errorf("trash emptied: %v", err)
	}
	if got := w.library(t); !maps.Equal(got, full) {
		t.Error("library changed by a refused undo")
	}
}

// The page lists each file once and counts the originals.
func TestEditView(t *testing.T) {
	w := newWorld(t)
	listed, originals := change.Originals(change.View(w.edited(t, ".flac")))
	if len(listed) != editTracks || originals != editTracks {
		t.Fatalf("%d originals, %+v", originals, listed)
	}
	// Where the copy comes from is of no interest: the file stays in place.
	if one := listed[0]; !one.Edited || one.From != "" || one.To != "library:Ann/Fog/1.flac" || len(one.Tags) != 2 {
		t.Errorf("%+v", one)
	}
}
