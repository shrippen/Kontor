package change_test

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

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
	of      string         // the library, "" for the music
	imports *time.Duration // so far: each gets its own, repeatable stamp in the trash
}

func newWorld(t *testing.T) world {
	t.Helper()
	d := testkit.Database(t)
	w := world{folders: testkit.Folders(t), db: d, imports: new(time.Duration)}
	if err := w.adopt(); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w world) service(writer change.Writer) *change.Service {
	return change.New(repos.NewChanges(w.db).Of(w.of), repos.NewMark(w.db).Of(w.of), writer, w.folders)
}

// adopt makes the folder the known library.
func (w world) adopt() error { return change.Libraries{w.of: w.good()}.Adopt(w.of) }

func (w world) good() *change.Service { return w.service(apply.New(w.folders, apply.Writable)) }

// planned stores an import of three tracks, with new tags.
func (w world) planned(t *testing.T, ext string) model.Change {
	t.Helper()
	return w.plannedAs(t, ext, "new", "Artist/[2018] Album")
}

// plannedAs is planned for these folders. The books take the cover along, as
// nothing of a book may stay behind.
func (w world) plannedAs(t *testing.T, ext, from, to string) model.Change {
	t.Helper()
	return w.plannedWith(t, ext, from, to, w.of != model.MusicLibrary)
}

// plannedWith is plannedAs; with sides the cover of the album comes along
// as a last step.
func (w world) plannedWith(t *testing.T, ext, from, to string, withSide bool) model.Change {
	t.Helper()
	return w.plannedTidy(t, ext, from, to, withSide, model.ImagesKeep)
}

// plannedTidy is plannedWith that cleans the copies; with ImagesDrop each
// source track has two pictures embedded.
func (w world) plannedTidy(t *testing.T, ext, from, to string, withSide bool, images model.ImageAction) model.Change {
	t.Helper()
	planned, err := w.good().Preview(w.imported(t, ext, from, to, withSide, images), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// imported is the plan of plannedTidy, not stored.
func (w world) imported(t *testing.T, ext, from, to string, withSide bool, images model.ImageAction) model.Change {
	t.Helper()
	testkit.Album(t, w.folders, from, ext, tracks)
	if images == model.ImagesDrop {
		for i := 1; i <= tracks; i++ {
			testkit.Pictures(t, filepath.Join(w.folders[model.RootInbox], from, fmt.Sprintf("track %d%s", i, ext)), 2)
		}
	}
	found, err := scan.Folder(w.folders, model.Place{Root: model.RootInbox, Rel: from})
	if err != nil {
		t.Fatal(err)
	}

	var wishes []plan.Wish
	for i, track := range found.Tracks {
		sum, err := scan.SumAt(w.folders, track.Place)
		if err != nil {
			t.Fatal(err)
		}
		tags := model.Tags{"ALBUM": {"Album"}, "ALBUMARTIST": {"Artist"}, "DATE": {"2018"}}
		if images == model.ImagesDrop {
			tags["COMMENT"] = []string{} // as an import that tidies wants it (E-18)
		}
		wishes = append(wishes, plan.Wish{Track: track, Sum: sum, Path: fmt.Sprintf("%s/01.%02d%s", to, i+1, ext), Tags: tags})
	}
	var sides []plan.Side
	if withSide {
		place := model.Place{Root: model.RootInbox, Rel: from + "/cover.jpg"}
		sum, err := scan.SumAt(w.folders, place)
		if err != nil {
			t.Fatal(err)
		}
		sides = append(sides, plan.Side{From: place, Sum: sum, Path: to + "/cover.jpg"})
	}
	planned, err := plan.Import(from, wishes, sides, nil, images)
	if err != nil {
		t.Fatal(err)
	}
	*w.imports += time.Second
	return plan.Clear(planned, from, replaceTime.Add(*w.imports))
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
				t.Error("inbox differs after undo")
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
	for at := range 2 * tracks {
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
		for at := range 2 * tracks {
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
	if _, err := w.good().Preview(planned, model.OriginOwner); !errors.Is(err, change.ErrTaken) {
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

func (w world) path(at model.Place) string { return filepath.Join(w.folders[at.Root], at.Rel) }

func (w world) failing(at int, how testkit.FailHow, then *testkit.Failing) *testkit.Failing {
	return &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how, Then: then}
}

// Edits of things the import never touched count as well: a tag it did not
// set, and a whole other file with the same tags.
func TestUndoSeesEveryEdit(t *testing.T) {
	for name, edit := range map[string]func(t *testing.T, path string){
		"other tag": func(t *testing.T, path string) {
			if err := taglib.WriteTags(path, model.Tags{"LYRICS": {"typed by hand"}}, 0); err != nil {
				t.Fatal(err)
			}
		},
		"other audio": func(t *testing.T, path string) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data[len(data)-1] ^= 0xff
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		w := newWorld(t)
		planned := w.planned(t, ".flac")
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		edit(t, w.path(planned.Steps[2].To))
		library := w.library(t)

		if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.library(t); !maps.Equal(got, library) {
			t.Errorf("%s: library changed", name)
		}
	}
}

// FLAC keeps its size when a tag changes, and the tag is not one the import
// sets: the preview is out of date all the same.
func TestApplySeesEveryEdit(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	if err := taglib.WriteTags(w.path(planned.Steps[0].From), model.Tags{"TITLE": {"new title 1"}}, 0); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("got %v", err)
	}
}

// The source of the last track vanishes while the first is copied: what is
// there already must go again.
func TestLostSourceTakesAllBack(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	library := w.library(t)

	losing := &losingWriter{Writer: apply.New(w.folders, apply.Writable), lose: w.path(planned.Steps[2].From)}
	if err := w.service(losing).Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("got %v", err)
	}
	if state := w.state(t, planned.ID); state != model.StateFailed {
		t.Errorf("state %s", state)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
}

type losingWriter struct {
	*apply.Writer
	lose string
}

func (l *losingWriter) Do(step model.Step) error {
	_ = os.Remove(l.lose)
	return l.Writer.Do(step)
}

// Dying while a failed import is taken back: the next start goes on taking
// back, and does not turn around.
func TestCrashWhileTakingBack(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashAfter} {
		for at := 3; at < 5; at++ {
			w := newWorld(t)
			planned := w.planned(t, ".flac")
			library := w.library(t)

			// Steps 0 and 1 work, 2 fails, 3 and 4 take back.
			failing := w.failing(2, testkit.FailError, &testkit.Failing{At: at, How: how})
			crash(t, func() { _ = w.service(failing).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatal(err)
			}
			if state := w.state(t, planned.ID); state != model.StateFailed {
				t.Errorf("crash %d at %d: state %s", how, at, state)
			}
			if got := w.library(t); !maps.Equal(got, library) {
				t.Errorf("crash %d at %d: library differs: %v", how, at, got)
			}
		}
	}
}

// An undo is a change like any other, with the same promises.
func TestUndoFailsAndCrashes(t *testing.T) {
	for at := range 2 * tracks {
		for _, how := range []testkit.FailHow{testkit.FailError, testkit.FailCrashBefore, testkit.FailCrashAfter} {
			w := newWorld(t)
			planned := w.planned(t, ".flac")
			empty := w.library(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			full := w.library(t)

			service := w.service(w.failing(at, how, nil))
			if how == testkit.FailError {
				if _, err := service.Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
					t.Errorf("undo: %v", err)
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
					t.Errorf("repair: %v", err)
				}
			}
			if got := w.library(t); !maps.Equal(got, empty) {
				t.Errorf("step %d, %d: library differs: %v", at, how, got)
			}
			if state := w.state(t, planned.ID); state != model.StateUndone {
				t.Errorf("step %d, %d: state %s", at, how, state)
			}
		}
	}
}

// A file someone else put into the folder blocks taking back one track. The
// others go, and once the owner has cleared it up a retry ends it.
func TestStuckCanBeRetried(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	library := w.library(t)

	crash(t, func() { _ = w.service(w.failing(2, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	odd := w.path(planned.Steps[0].To)
	testkit.Audio(t, odd, model.Tags{"TITLE": {"someone else's"}})

	if err := w.good().Repair(); !errors.Is(err, change.ErrChanged) {
		t.Errorf("repair: %v", err)
	}
	if state := w.state(t, planned.ID); state != model.StateStuck {
		t.Fatalf("state %s", state)
	}
	if got := w.library(t); len(got) != 4 {
		t.Errorf("only the odd file may stay: %v", got)
	}

	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Retry(planned.ID); err != nil {
		t.Errorf("retry: %v", err)
	}
	if state := w.state(t, planned.ID); state != model.StateFailed {
		t.Errorf("state %s", state)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
}

// Nothing else may write before an interrupted change is finished.
func TestApplyRepairsFirst(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	crash(t, func() { _ = w.service(w.failing(1, testkit.FailCrashBefore, nil)).Apply(planned.ID) })

	if err := w.good().Apply(999); !errors.Is(err, repos.ErrNoChange) {
		t.Errorf("got %v", err)
	}
	if state := w.state(t, planned.ID); state != model.StateApplied {
		t.Errorf("state %s", state)
	}
}

// The library is not mounted: its folder is there, but empty.
func TestEmptyMountIsNoLibrary(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	crash(t, func() { _ = w.service(w.failing(1, testkit.FailCrashBefore, nil)).Apply(planned.ID) })

	root := w.folders[model.RootLibrary]
	if err := errors.Join(os.Rename(root, root+".away"), os.Mkdir(root, 0o755)); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Repair(); !errors.Is(err, change.ErrLibrary) {
		t.Errorf("repair: %v", err)
	}
	if got := w.library(t); len(got) != 1 {
		t.Errorf("wrote into the empty folder: %v", got)
	}

	if err := errors.Join(os.Remove(root), os.Rename(root+".away", root)); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Repair(); err != nil {
		t.Errorf("mounted again: %v", err)
	}
	if state := w.state(t, planned.ID); state != model.StateApplied {
		t.Errorf("state %s", state)
	}
}

// A broken file that came into the folder later stays there, but must not
// keep the undo from ending.
func TestUndoNextToBrokenFile(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	odd := filepath.Join(w.folders[model.RootLibrary], planned.Folder, "bonus.flac")
	if err := os.WriteFile(odd, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := w.good().Undo(planned.ID)
	if state := w.state(t, planned.ID); state != model.StateUndone {
		t.Errorf("state %s: %v", state, err)
	}
	if got := w.library(t); len(got) != 4 {
		t.Errorf("only the broken file may stay: %v", got)
	}
}

// Something is in the trash where the file should go: the change is stuck
// and can be retried, it does not stay open.
func TestTrashInTheWay(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	stored, err := w.good().Get(planned.ID)
	if err != nil {
		t.Fatal(err)
	}
	odd := w.path(plan.ReverseStep(stored, stored.Steps[0]).To)
	testkit.Audio(t, odd, model.Tags{"TITLE": {"old"}})
	library := w.library(t)

	if err := w.service(w.failing(1, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, apply.ErrExists) {
		t.Errorf("got %v", err)
	}
	if state := w.state(t, planned.ID); state != model.StateStuck {
		t.Errorf("state %s", state)
	}
	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Retry(planned.ID); err != nil {
		t.Error(err)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
}

// A change that cannot end now must not block the other albums.
func TestOthersGoOn(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	other := w.plannedAs(t, ".flac", "other", "Artist/[2019] Other")
	same := w.plannedAs(t, ".flac", "same", planned.Folder)
	crash(t, func() { _ = w.service(w.failing(0, testkit.FailCrashBefore, nil)).Apply(planned.ID) })

	blocked := &blockedWriter{Writer: apply.New(w.folders, apply.Writable), folder: planned.Folder}
	if err := w.service(blocked).Apply(other.ID); err != nil {
		t.Errorf("other album: %v", err)
	}
	// Retry is for stuck changes only; this one the next command tries.
	if err := w.service(blocked).Apply(same.ID); !errors.Is(err, change.ErrUnfinished) || strings.Contains(err.Error(), "kontor retry") {
		t.Errorf("same album: %v", err)
	}
	if state := w.state(t, other.ID); state != model.StateApplied {
		t.Errorf("other album: state %s", state)
	}
	if state := w.state(t, planned.ID); state != model.StateReverting {
		t.Errorf("state %s", state)
	}
	if err := w.good().Repair(); err != nil || w.state(t, planned.ID) != model.StateFailed {
		t.Errorf("later repair: %v", err)
	}
}

// blockedWriter has a disk error in one folder.
type blockedWriter struct {
	*apply.Writer
	folder string
}

func (b *blockedWriter) Status(step model.Step) (apply.Status, error) {
	if filepath.Dir(step.To.Rel) == b.folder {
		return "", testkit.ErrFail
	}
	return b.Writer.Status(step)
}

// On the very first write an empty folder may be a mount point: ask.
func TestFirstLibrary(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	mark := filepath.Join(w.folders[model.RootLibrary], scan.MarkName)
	forget := func() {
		t.Helper()
		if _, err := w.db.Exec("DELETE FROM meta"); err != nil {
			t.Fatal(err)
		}
	}

	forget()
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrNewLibrary) {
		t.Errorf("empty: %v", err)
	}
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], "Someone/Album/1.flac"), nil)
	if err := w.good().Apply(planned.ID); err != nil {
		t.Errorf("not empty: %v", err)
	}

	// The mark got lost: refused, until the owner says it is the one.
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrLibrary) {
		t.Errorf("no mark: %v", err)
	}
	if err := w.adopt(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Errorf("adopted: %v", err)
	}
}

// An import is stuck and the owner clears the folder and imports the album
// again. The files are the same as the first import's, so its retry would
// take them away: the first must be ended before.
func TestStuckComesFirst(t *testing.T) {
	w := newWorld(t)
	first := w.planned(t, ".flac")
	second := w.plannedAs(t, ".flac", "new", first.Folder)

	crash(t, func() { _ = w.service(w.failing(2, testkit.FailCrashBefore, nil)).Apply(first.ID) })
	odd := w.path(first.Steps[1].To)
	testkit.Audio(t, odd, model.Tags{"TITLE": {"someone else's"}})
	_ = w.good().Repair()
	if state := w.state(t, first.ID); state != model.StateStuck {
		t.Fatalf("state %s", state)
	}
	if err := os.RemoveAll(filepath.Dir(odd)); err != nil {
		t.Fatal(err)
	}

	if err := w.good().Apply(second.ID); !errors.Is(err, change.ErrUnfinished) || !strings.Contains(err.Error(), "kontor retry") {
		t.Errorf("second import: %v", err)
	}
	if err := w.good().Retry(first.ID); err != nil {
		t.Errorf("retry: %v", err)
	}
	if err := w.good().Apply(second.ID); err != nil {
		t.Errorf("second import after the retry: %v", err)
	}
	if _, err := w.good().Undo(second.ID); err != nil {
		t.Errorf("undo: %v", err)
	}
}

// Adopt must not take an empty mount point for the known library.
func TestAdoptRefusesEmptyMount(t *testing.T) {
	w := newWorld(t)
	if err := os.Remove(filepath.Join(w.folders[model.RootLibrary], scan.MarkName)); err != nil {
		t.Fatal(err)
	}
	if err := w.adopt(); !errors.Is(err, change.ErrLibrary) {
		t.Errorf("got %v", err)
	}
}

// The owner deleted the folder by hand and imported the album again: the
// files are the second import's now, undoing the first must not take them.
func TestUndoLeavesLaterImport(t *testing.T) {
	w := newWorld(t)
	first := w.planned(t, ".flac")
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(w.folders[model.RootLibrary], first.Folder)); err != nil {
		t.Fatal(err)
	}
	second := w.planned(t, ".flac")
	if err := w.good().Apply(second.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := w.good().Undo(first.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("first: %v", err)
	}
	if _, err := w.good().Undo(second.ID); err != nil {
		t.Errorf("second: %v", err)
	}
}

// A run beside the changes, such as a scan, waits for them and they for
// it; read-only, no change runs, so it needs no lock.
func TestAlone(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")

	applied := make(chan error, 1)
	err := w.good().Alone(func() error {
		go func() { applied <- w.good().Apply(planned.ID) }()
		select {
		case err := <-applied:
			t.Errorf("applied while alone: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-applied; err != nil {
		t.Errorf("apply after: %v", err)
	}

	ran := false
	readOnly := w.service(apply.New(w.folders, apply.ReadOnly))
	if err := readOnly.Alone(func() error { ran = true; return nil }); err != nil || !ran {
		t.Errorf("read-only: ran %v, %v", ran, err)
	}
}

// The owner removed the first import by hand and imported the album again
// elsewhere: an old preview of the first must not bring it in a third
// time.
func TestImportOnceAfterRemoval(t *testing.T) {
	w := newWorld(t)
	first := w.plannedAs(t, ".flac", "new", "A/[2018] One")
	old := w.plannedAs(t, ".flac", "new", "A/[2018] One")
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(w.folders[model.RootLibrary], "A")); err != nil {
		t.Fatal(err)
	}
	second := w.plannedAs(t, ".flac", "new", "B/[2018] Two")
	if err := w.good().Apply(second.ID); err != nil {
		t.Fatal(err)
	}

	// Its files left the inbox; even copied back there, it stays refused.
	testkit.Album(t, w.folders, "new", ".flac", tracks)
	if err := w.good().Apply(old.ID); !errors.Is(err, change.ErrImported) {
		t.Errorf("old preview: %v, want ErrImported", err)
	}
}
