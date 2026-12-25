package change_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const (
	joinFolder = "Artist/[2018] Album"
	// The album held two titles; the join adds three and a cover.
	joinHeld  = 2
	joinSteps = tracks + 1
	// Then each original leaves the inbox.
	joinLeaving = joinSteps
)

// halfAlbum puts two titles and a file Kontor does not know into the
// library and the catalogue.
func (w world) halfAlbum(t *testing.T) {
	t.Helper()
	dir := filepath.Join(w.folders[model.RootLibrary], joinFolder)
	for _, name := range []string{"a.flac", "b.flac"} {
		testkit.Audio(t, filepath.Join(dir, name), model.Tags{"ALBUM": {"Album"}, "TITLE": {name}})
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.catalogue(t, joinFolder)
}

// joining is an import of three tracks and a cover into the album's folder,
// not stored.
func (w world) joining(t *testing.T) model.Change {
	t.Helper()
	planned := w.imported(t, ".flac", "more", joinFolder, true, model.ImagesKeep)
	planned.Joins = []string{"a.flac", "b.flac"}
	return planned
}

func (w world) plannedJoin(t *testing.T) model.Change {
	t.Helper()
	planned, err := w.good().Preview(w.joining(t), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// counted is the number of tracks the catalogue has for the folder.
func (w world) counted(t *testing.T, folder string) int {
	t.Helper()
	album, err := repos.NewAlbums(w.db).Get(folder)
	if err != nil {
		t.Fatal(err)
	}
	return album.Tracks
}

// The join adds its files and leaves the others byte for byte; its undo
// puts only the added ones in the trash and keeps the folder.
func TestJoinAndUndo(t *testing.T) {
	w := newWorld(t)
	w.halfAlbum(t)
	before := w.library(t)
	planned := w.plannedJoin(t)

	if got, err := w.good().Get(planned.ID); err != nil || len(got.Joins) != joinHeld {
		t.Fatalf("stored joins %v %v", got.Joins, err)
	}
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	full := w.library(t)
	for path, sum := range before {
		if full[path] != sum {
			t.Errorf("%s changed", path)
		}
	}
	if len(full) != len(before)+joinSteps || w.counted(t, joinFolder) != joinHeld+tracks {
		t.Errorf("%d files more, %d tracks in the catalogue", len(full)-len(before), w.counted(t, joinFolder))
	}

	undone, err := w.good().Undo(planned.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.library(t); !maps.Equal(got, before) {
		t.Errorf("library differs after undo: %v", got)
	}
	if len(w.trash(t)) == 0 || w.counted(t, joinFolder) != joinHeld {
		t.Errorf("trash %v, %d tracks", w.trash(t), w.counted(t, joinFolder))
	}
	if got, _ := w.good().Get(undone.ID); len(got.Joins) != joinHeld {
		t.Errorf("the undo joins %v", got.Joins)
	}
}

// An error at any step takes all back.
func TestJoinErrorAtEveryStep(t *testing.T) {
	for at := range joinSteps + joinLeaving {
		w := newWorld(t)
		w.halfAlbum(t)
		planned := w.plannedJoin(t)
		before := w.library(t)

		if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("step %d: %v", at, err)
		}
		if got := w.library(t); !maps.Equal(got, before) {
			t.Errorf("step %d: library differs: %v", at, got)
		}
		if w.state(t, planned.ID) != model.StateFailed || w.counted(t, joinFolder) != joinHeld {
			t.Errorf("step %d: state %s", at, w.state(t, planned.ID))
		}
	}
}

// Whenever the program dies, the next start finishes the join, and undo
// gives the album back as it was.
func TestJoinCrashIsRepaired(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range joinSteps + joinLeaving {
			name := fmt.Sprintf("crash %d at %d", how, at)
			w := newWorld(t)
			w.halfAlbum(t)
			planned := w.plannedJoin(t)
			before := w.library(t)

			crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if w.state(t, planned.ID) != model.StateApplied || len(w.library(t)) != len(before)+joinSteps {
				t.Errorf("%s: state %s, %v", name, w.state(t, planned.ID), w.library(t))
			}
			if w.counted(t, joinFolder) != joinHeld+tracks {
				t.Errorf("%s: %d tracks", name, w.counted(t, joinFolder))
			}
			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Errorf("%s: undo: %v", name, err)
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("%s: library differs after undo: %v", name, got)
			}
		}
	}
}

// The undo of a join is a change like any other: an error takes it back, a
// crash is repaired.
func TestJoinUndoFailsAndCrashes(t *testing.T) {
	for at := range joinSteps + joinLeaving {
		for _, how := range []testkit.FailHow{testkit.FailError, testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
			name := fmt.Sprintf("how %d at %d", how, at)
			w := newWorld(t)
			w.halfAlbum(t)
			before := w.library(t)
			planned := w.plannedJoin(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			full := w.library(t)

			service := w.service(w.failing(at, how, nil))
			if how == testkit.FailError {
				if _, err := service.Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
					t.Errorf("%s: undo: %v", name, err)
				}
				if got := w.library(t); !maps.Equal(got, full) {
					t.Errorf("%s: failed undo left %v", name, got)
				}
				if _, err := w.good().Undo(planned.ID); err != nil {
					t.Errorf("%s: second undo: %v", name, err)
				}
			} else {
				crash(t, func() { _, _ = service.Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Errorf("%s: repair: %v", name, err)
				}
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("%s: library differs: %v", name, got)
			}
			if w.state(t, planned.ID) != model.StateUndone || w.counted(t, joinFolder) != joinHeld {
				t.Errorf("%s: state %s", name, w.state(t, planned.ID))
			}
		}
	}
}

// The folder changed between preview and apply: nothing is done.
func TestJoinChangedSincePreview(t *testing.T) {
	write := func(name string) func(t *testing.T, dir string) {
		return func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	remove := func(name string) func(t *testing.T, dir string) {
		return func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, edit := range map[string]func(t *testing.T, dir string){
		"a track more":              func(t *testing.T, dir string) { testkit.Audio(t, filepath.Join(dir, "c.flac"), model.Tags{}) },
		"a track less":              remove("b.flac"),
		"the folder gone":           remove("."),
		"a target in capitals":      write("COVER.JPG"),
		"a target of the same name": write("cover.jpg"),
	} {
		w := newWorld(t)
		w.halfAlbum(t)
		planned := w.plannedJoin(t)
		edit(t, filepath.Join(w.folders[model.RootLibrary], joinFolder))
		library := w.library(t)

		if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.library(t); !maps.Equal(got, library) {
			t.Errorf("%s: library changed: %v", name, got)
		}
		if w.state(t, planned.ID) != model.StatePlanned {
			t.Errorf("%s: state %s", name, w.state(t, planned.ID))
		}
	}
}

// A target that is there in another spelling is refused at the preview.
func TestJoinPreviewRefusesSpelling(t *testing.T) {
	w := newWorld(t)
	w.halfAlbum(t)
	if err := os.WriteFile(filepath.Join(w.folders[model.RootLibrary], joinFolder, "Cover.JPG"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Preview(w.joining(t), model.OriginOwner); !errors.Is(err, change.ErrChanged) {
		t.Errorf("got %v", err)
	}
}

// The import that made the album is taken back only after the join.
func TestJoinBlocksUndoOfImport(t *testing.T) {
	w := newWorld(t)
	first := w.planned(t, ".flac")
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}
	join := w.imported(t, ".flac", "more", joinFolder, false, model.ImagesKeep)
	for i := range join.Steps {
		join.Steps[i].To.Rel = fmt.Sprintf("%s/02.%02d.flac", joinFolder, i+1)
	}
	join.Joins = []string{"01.01.flac", "01.02.flac", "01.03.flac"}
	join, err := w.good().Preview(join, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(join.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := w.good().Undo(first.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("got %v", err)
	}
	for _, id := range []int64{join.ID, first.ID} {
		if _, err := w.good().Undo(id); err != nil {
			t.Errorf("undo %d: %v", id, err)
		}
	}
}

// A folder that cannot be read refuses the import as changed, and is named.
func TestJoinUnreadFolder(t *testing.T) {
	w := newWorld(t)
	w.halfAlbum(t)
	planned := w.plannedJoin(t)
	dir := filepath.Join(w.folders[model.RootLibrary], joinFolder)
	if err := errors.Join(os.Rename(dir, dir+".away"), os.WriteFile(dir, nil, 0o644)); err != nil {
		t.Fatal(err)
	}

	err := w.good().Apply(planned.ID)
	if !errors.Is(err, change.ErrChanged) || !strings.Contains(err.Error(), ": "+joinFolder+": ") {
		t.Errorf("%v", err)
	}
}
