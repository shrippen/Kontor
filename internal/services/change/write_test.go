package change_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

const (
	writtenTitles = 2
	writtenSteps  = writtenTitles + 1
	// The originals then leave the inbox, one step each.
	allWritten     = writtenSteps + writtenTitles
	writtenContent = "[00:01.00]hello\n"
	writtenFolder  = "Artist/[2018] Album"
)

// plannedWrite stores an import of two titles and a new file, written last.
func (w world) plannedWrite(t *testing.T) model.Change {
	t.Helper()
	testkit.Album(t, w.folders, "new", ".flac", writtenTitles)
	found, err := scan.Folder(w.folders, model.Place{Root: model.RootInbox, Rel: "new"})
	if err != nil {
		t.Fatal(err)
	}

	var wishes []plan.Wish
	for i, track := range found.Tracks {
		sum, err := scan.SumAt(w.folders, track.Place)
		if err != nil {
			t.Fatal(err)
		}
		wishes = append(wishes, plan.Wish{Track: track, Sum: sum, Path: fmt.Sprintf("%s/01.%02d.flac", writtenFolder, i+1),
			Tags: model.Tags{"ALBUM": {"Album"}, "ALBUMARTIST": {"Artist"}, "DATE": {"2018"}}})
	}
	written := []plan.Written{{Path: writtenFolder + "/01.01.lrc", Content: writtenContent}}

	planned, err := plan.Import("new", wishes, nil, written, model.ImagesKeep)
	if err != nil {
		t.Fatal(err)
	}
	planned = plan.Clear(planned, "new", replaceTime)
	if planned, err = w.good().Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	return planned
}

// The written file is in the library after the import; undo takes it to
// the trash and leaves the library as it was.
func TestWriteImportAndUndo(t *testing.T) {
	w := newWorld(t)
	planned := w.plannedWrite(t)
	library := w.library(t)

	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	lrc := filepath.Join(w.folders[model.RootLibrary], writtenFolder, "01.01.lrc")
	if got, err := os.ReadFile(lrc); err != nil || string(got) != writtenContent {
		t.Errorf("written file %q %v", got, err)
	}
	if album, err := w.good().Get(planned.ID); err != nil || album.Steps[writtenTitles].ToSum != model.ContentSum(writtenContent) {
		t.Errorf("to sum: %+v %v", album.Steps, err)
	}

	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
	var inTrash []string
	for path := range testkit.Tree(t, w.folders[model.RootTrash]) {
		if strings.HasSuffix(path, "01.01.lrc") {
			inTrash = append(inTrash, path)
		}
	}
	if len(inTrash) != 1 {
		t.Errorf("the written file is not in the trash once: %v", inTrash)
	}
}

// An error at any step, the write step included, takes all back.
func TestWriteErrorAtEveryStep(t *testing.T) {
	for at := range allWritten {
		w := newWorld(t)
		planned := w.plannedWrite(t)
		library := w.library(t)

		failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at}
		if err := w.service(failing).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("at %d: %v", at, err)
		}
		if got := w.library(t); !maps.Equal(got, library) || w.state(t, planned.ID) != model.StateFailed {
			t.Errorf("at %d: not taken back: %v", at, got)
		}
	}
}

// A crash before, during and after any step, the write step included, is
// repaired; undo then gives the old library.
func TestWriteCrashAtEveryStep(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range allWritten {
			w := newWorld(t)
			planned := w.plannedWrite(t)
			library := w.library(t)

			failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
			crash(t, func() { _ = w.service(failing).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("crash %d at %d: %v", how, at, err)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("crash %d at %d: state %s", how, at, state)
			}
			// Library, artist, album, the titles and the written file.
			if got := w.library(t); len(got) != 3+writtenSteps {
				t.Errorf("crash %d at %d: %v", how, at, got)
			}
			lrc := filepath.Join(w.folders[model.RootLibrary], writtenFolder, "01.01.lrc")
			if got, err := os.ReadFile(lrc); err != nil || string(got) != writtenContent {
				t.Errorf("crash %d at %d: written file %q %v", how, at, got, err)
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
