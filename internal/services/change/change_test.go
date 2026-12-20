package change_test

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const tracks = 3

type world struct {
	folders files.Folders
	db      *sql.DB
}

func newWorld(t *testing.T) world {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return world{folders: testkit.Folders(t), db: d}
}

func (w world) service(writer change.Writer) *change.Service {
	return change.New(repos.NewChanges(w.db), writer, w.folders)
}

func (w world) good() *change.Service { return w.service(apply.New(w.folders, apply.Writable)) }

// planned stores an import of three tracks, with new tags.
func (w world) planned(t *testing.T, ext string) model.Change {
	t.Helper()
	testkit.Album(t, w.folders, "new", ext, tracks)
	found, err := scan.Folder(w.folders, model.Place{Root: model.RootInbox, Rel: "new"})
	if err != nil {
		t.Fatal(err)
	}

	var wishes []plan.Wish
	for i, track := range found.Tracks {
		wishes = append(wishes, plan.Wish{Track: track, Path: fmt.Sprintf("Artist/[2018] Album/01.%02d%s", i+1, ext),
			Tags: model.Tags{"ALBUM": {"Album"}, "ALBUMARTIST": {"Artist"}, "DATE": {"2018"}}})
	}
	planned, err := plan.Import("new", wishes)
	if err != nil {
		t.Fatal(err)
	}
	planned, err = w.good().Preview(planned)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

func (w world) library(t *testing.T) map[string]string {
	return testkit.Tree(t, w.folders[model.RootLibrary])
}

func (w world) state(t *testing.T, id int64) model.ChangeState {
	t.Helper()
	found, err := w.good().Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return found.State
}

func TestImportAndUndo(t *testing.T) {
	for _, ext := range testkit.Formats {
		t.Run(ext, func(t *testing.T) {
			w := newWorld(t)
			planned := w.planned(t, ext)
			inbox, library := testkit.Tree(t, w.folders[model.RootInbox]), w.library(t)

			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			album, err := repos.NewAlbums(w.db).Get("Artist/[2018] Album")
			if err != nil || album.Tracks != tracks || album.Title != "Album" || album.Year != 2018 {
				t.Errorf("catalogue: %+v %v", album, err)
			}

			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Fatal(err)
			}
			if got := w.library(t); !maps.Equal(got, library) {
				t.Errorf("library differs: %v", got)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
				t.Error("inbox changed")
			}
			if state := w.state(t, planned.ID); state != model.StateUndone {
				t.Errorf("state %s", state)
			}
			if _, err := repos.NewAlbums(w.db).Get("Artist/[2018] Album"); !errors.Is(err, sql.ErrNoRows) {
				t.Errorf("still in the catalogue: %v", err)
			}
		})
	}
}

// A step that fails leaves the library as it was.
func TestFailureTakesAllBack(t *testing.T) {
	for at := range tracks {
		w := newWorld(t)
		planned := w.planned(t, ".flac")
		library := w.library(t)

		failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at}
		if err := w.service(failing).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("step %d: %v", at, err)
		}
		if state := w.state(t, planned.ID); state != model.StateFailed {
			t.Errorf("step %d: state %s", at, state)
		}
		if got := w.library(t); !maps.Equal(got, library) {
			t.Errorf("step %d: library differs: %v", at, got)
		}
	}
}

// Whenever the program dies, the next start finishes the change, and the
// result is the same as without a crash.
func TestCrashIsRepaired(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range tracks {
			w := newWorld(t)
			planned := w.planned(t, ".flac")
			library := w.library(t)

			failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
			crash(t, func() { _ = w.service(failing).Apply(planned.ID) })
			if state := w.state(t, planned.ID); state != model.StateRunning {
				t.Fatalf("crash %d at %d: state %s", how, at, state)
			}

			if err := w.good().Repair(); err != nil {
				t.Fatalf("crash %d at %d: %v", how, at, err)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("crash %d at %d: state %s", how, at, state)
			}
			// Library, artist, album and the tracks: nothing half written.
			if got := w.library(t); len(got) != 3+tracks {
				t.Errorf("crash %d at %d: %v", how, at, got)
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

func crash(t *testing.T, run func()) {
	t.Helper()
	defer func() {
		if recover() != testkit.Crash {
			t.Fatal("no crash")
		}
	}()
	run()
}

// Someone edited a track after the import: undo must not take that away.
func TestUndoRefusesLaterEdit(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	to := planned.Steps[1].To
	testkit.Audio(t, filepath.Join(w.folders[to.Root], to.Rel), model.Tags{"ALBUM": {"mine"}})
	library := w.library(t)

	if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("got %v", err)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Error("library changed")
	}
}

func TestApplyRefuses(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")

	if err := w.service(apply.New(w.folders, apply.ReadOnly)).Apply(planned.ID); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("read-only: %v", err)
	}

	from := planned.Steps[0].From
	testkit.Audio(t, filepath.Join(w.folders[from.Root], from.Rel), model.Tags{"ALBUM": {"edited after the preview"}})
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("edited source: %v", err)
	}
	if state := w.state(t, planned.ID); state != model.StatePlanned {
		t.Errorf("state %s", state)
	}
}

// Another edition already has the folder: its tracks have other names, so no
// single file is in the way, but the two must not mix.
func TestImportNeedsItsOwnFolder(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], planned.Folder, "01.01 - Other.flac"), model.Tags{"TITLE": {"Other"}})
	library := w.library(t)

	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrTaken) {
		t.Errorf("apply: %v", err)
	}
	if _, err := w.good().Preview(planned); !errors.Is(err, change.ErrTaken) {
		t.Errorf("preview: %v", err)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Error("library changed")
	}
}

func TestNoSecondRun(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrState) {
		t.Errorf("second apply: %v", err)
	}

	undo, err := w.good().Undo(planned.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{planned.ID, undo.ID} {
		if _, err := w.good().Undo(id); !errors.Is(err, change.ErrState) {
			t.Errorf("undo %d: %v", id, err)
		}
	}
}
