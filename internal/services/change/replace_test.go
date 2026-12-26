package change_test

import (
	"bytes"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const (
	oldFolder = "Old/[2000] Album"
	newFolder = "Artist/[2018] Album"
	// The files of the old album: two titles, a cover, a file in a
	// subfolder and one Kontor does not know.
	oldFiles = 5
	// The new album: three titles and the cover.
	newFiles = 4
	// Old album out, new one in, its originals out of the inbox.
	replaceSteps = oldFiles + 2*newFiles
)

var replaceTime = time.Date(2026, 12, 22, 3, 4, 5, 0, time.UTC)

// replacedAt is the folder of the trash the old album is put in.
const replacedAt = "20261222-030405-replaced/" + oldFolder

// oldAlbum puts an album into the library and the catalogue. Its cover has
// the name of the new album's cover.
func (w world) oldAlbum(t *testing.T) {
	t.Helper()
	dir := filepath.Join(w.folders[model.RootLibrary], oldFolder)
	for _, name := range []string{"01.flac", "02.flac"} {
		testkit.Audio(t, filepath.Join(dir, name), model.Tags{"ALBUM": {"Old"}, "ARTIST": {"Old Artist"}, "TITLE": {name}, "MUSICBRAINZ_ALBUMID": {"old-release"}})
	}
	for name, content := range map[string]string{"cover.jpg": "old cover", "notes.txt": "mine", "Scans/back.txt": "scan"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.catalogue(t, oldFolder)
}

// catalogue reads a library folder into the catalogue, as a scan does.
func (w world) catalogue(t *testing.T, folder string) {
	t.Helper()
	found, err := scan.Here(w.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		t.Fatal(err)
	}
	if err := repos.NewAlbums(w.db).Put([]model.Entry{checks.Entry(found)}); err != nil {
		t.Fatal(err)
	}
}

// inCatalogue says whether the catalogue has an album in the folder.
func (w world) inCatalogue(t *testing.T, folder string) bool {
	t.Helper()
	_, err := repos.NewAlbums(w.db).Get(folder)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return err == nil
}

// plannedReplace stores the import of the new album into folder to that
// puts the old album in the trash first.
func (w world) plannedReplace(t *testing.T, to string) model.Change {
	t.Helper()
	planned, err := plan.Replace(w.imported(t, ".flac", "new", to, true, model.ImagesKeep), oldFolder, w.held(t, oldFolder), replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	if planned, err = w.good().Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	return planned
}

// held lists the files of a library folder with their hashes.
func (w world) held(t *testing.T, folder string) []plan.Held {
	t.Helper()
	names, err := scan.Names(w.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		t.Fatal(err)
	}
	var out []plan.Held
	for _, name := range names {
		sum, err := scan.SumAt(w.folders, model.Place{Root: model.RootLibrary, Rel: folder + "/" + name})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, plan.Held{Name: name, Sum: sum})
	}
	return out
}

// below is a tree with the names relative to dir, so worlds compare.
func below(tree map[string]string, dir string) map[string]string {
	out := map[string]string{}
	for path, sum := range tree {
		out[strings.TrimPrefix(path, dir)] = sum
	}
	return out
}

func (w world) trash(t *testing.T) map[string]string {
	t.Helper()
	return below(testkit.Tree(t, w.folders[model.RootTrash]), w.folders[model.RootTrash])
}

// replaceTargets are the two places the new album may go: into the folder
// of the old one, or into another.
var replaceTargets = map[string]string{"same folder": oldFolder, "other folder": newFolder}

// The plan puts every file of the old album in the trash, the unknown ones
// and those in subfolders too, before the copies.
func TestReplaceSteps(t *testing.T) {
	w := newWorld(t)
	w.oldAlbum(t)
	planned := w.plannedReplace(t, newFolder)

	if len(planned.Steps) != replaceSteps || planned.Replaces != oldFolder {
		t.Fatalf("%d steps, replaces %q", len(planned.Steps), planned.Replaces)
	}
	for i, step := range planned.Steps {
		wantKind := model.StepCopy
		if i < oldFiles || i >= oldFiles+newFiles {
			wantKind = model.StepMove
		}
		if step.Kind != wantKind {
			t.Errorf("step %d is a %s, want %s", i, step.Kind, wantKind)
		}
	}
	got, err := w.good().Get(planned.ID)
	if err != nil || got.Replaces != oldFolder || len(got.Steps) != len(planned.Steps) {
		t.Errorf("stored: %+v %v", got.Replaces, err)
	}
}

// The old album is in the trash, the new one in the catalogue; undo gives
// the old library back byte for byte and puts the new album in the trash.
func TestReplaceAndUndo(t *testing.T) {
	for name, to := range replaceTargets {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.oldAlbum(t)
			before := w.library(t)
			planned := w.plannedReplace(t, to)

			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			w.replaced(t, to)

			undone, err := w.good().Undo(planned.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("library differs after undo: %v", got)
			}
			if !w.inCatalogue(t, oldFolder) || w.inCatalogue(t, to) != (to == oldFolder) {
				t.Errorf("catalogue after undo: old %v, new %v", w.inCatalogue(t, oldFolder), w.inCatalogue(t, to))
			}
			if got := w.trash(t); got["/"+replacedAt+"/notes.txt"] != "" {
				t.Errorf("the old album is still in the trash: %v", got)
			}
			if w.state(t, planned.ID) != model.StateUndone || w.state(t, undone.ID) != model.StateApplied {
				t.Errorf("states %s, %s", w.state(t, planned.ID), w.state(t, undone.ID))
			}
		})
	}
}

// replaced checks the world after the replacement into folder to.
func (w world) replaced(t *testing.T, to string) {
	t.Helper()
	library := below(w.library(t), w.folders[model.RootLibrary])
	for _, file := range []string{"/" + to + "/01.01.flac", "/" + to + "/cover.jpg"} {
		if _, ok := library[file]; !ok {
			t.Errorf("%s missing: %v", file, library)
		}
	}
	for _, file := range []string{"notes.txt", "Scans/back.txt", "01.flac"} {
		if _, ok := library["/"+oldFolder+"/"+file]; ok && to != oldFolder {
			t.Errorf("%s of the old album is still in the library", file)
		}
		kept, err := os.ReadFile(filepath.Join(w.folders[model.RootTrash], replacedAt, file))
		if err != nil {
			t.Errorf("%s not in the trash: %v", file, err)
		}
		if file == "notes.txt" && string(kept) != "mine" {
			t.Errorf("notes %q", kept)
		}
	}
	if got, err := os.ReadFile(filepath.Join(w.folders[model.RootLibrary], to, "cover.jpg")); err != nil || !bytes.Equal(got, testkit.Cover(t)) {
		t.Errorf("cover %q %v", got, err)
	}
	if !w.inCatalogue(t, to) || w.inCatalogue(t, oldFolder) == (to != oldFolder) {
		t.Errorf("catalogue: new %v, old %v", w.inCatalogue(t, to), w.inCatalogue(t, oldFolder))
	}
}

// An error at any step takes all back: the old album stays where it is.
func TestReplaceErrorAtEveryStep(t *testing.T) {
	for name, to := range replaceTargets {
		for at := range replaceSteps {
			w := newWorld(t)
			w.oldAlbum(t)
			planned := w.plannedReplace(t, to)
			before := w.library(t)

			if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s, step %d: %v", name, at, err)
			}
			if state := w.state(t, planned.ID); state != model.StateFailed {
				t.Errorf("%s, step %d: state %s", name, at, state)
			}
			if got := w.library(t); !maps.Equal(got, before) {
				t.Errorf("%s, step %d: library differs: %v", name, at, got)
			}
			if !w.inCatalogue(t, oldFolder) || (to != oldFolder && w.inCatalogue(t, to)) {
				t.Errorf("%s, step %d: catalogue changed", name, at)
			}
		}
	}
}

// Whenever the program dies, the next start finishes the change: the
// library is as after a run without a crash, and undo gives the old one back.
func TestReplaceCrashIsRepaired(t *testing.T) {
	for name, to := range replaceTargets {
		clean := newWorld(t)
		clean.oldAlbum(t)
		if err := clean.good().Apply(clean.plannedReplace(t, to).ID); err != nil {
			t.Fatal(err)
		}
		want, wantTrash := below(clean.library(t), clean.folders[model.RootLibrary]), clean.trash(t)

		for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
			for at := range replaceSteps {
				w := newWorld(t)
				w.oldAlbum(t)
				planned := w.plannedReplace(t, to)
				before := w.library(t)

				crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s, crash %d at %d: %v", name, how, at, err)
				}
				if state := w.state(t, planned.ID); state != model.StateApplied {
					t.Errorf("%s, crash %d at %d: state %s", name, how, at, state)
				}
				if got := below(w.library(t), w.folders[model.RootLibrary]); !maps.Equal(got, want) {
					t.Errorf("%s, crash %d at %d: library differs: %v", name, how, at, got)
				}
				if got := w.trash(t); !maps.Equal(got, wantTrash) {
					t.Errorf("%s, crash %d at %d: trash differs: %v", name, how, at, got)
				}
				if !w.inCatalogue(t, to) || w.inCatalogue(t, oldFolder) == (to != oldFolder) {
					t.Errorf("%s, crash %d at %d: catalogue", name, how, at)
				}

				if _, err := w.good().Undo(planned.ID); err != nil {
					t.Errorf("%s, crash %d at %d: undo: %v", name, how, at, err)
				}
				if got := w.library(t); !maps.Equal(got, before) {
					t.Errorf("%s, crash %d at %d: library differs after undo", name, how, at)
				}
			}
		}
	}
}

// An undo of a replacement is a change like any other: an error takes it
// back, a crash is repaired, and in the end the old album is back.
func TestReplaceUndoFailsAndCrashes(t *testing.T) {
	for name, to := range replaceTargets {
		for at := range replaceSteps {
			for _, how := range []testkit.FailHow{testkit.FailError, testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
				w := newWorld(t)
				w.oldAlbum(t)
				before := w.library(t)
				planned := w.plannedReplace(t, to)
				if err := w.good().Apply(planned.ID); err != nil {
					t.Fatal(err)
				}
				full := w.library(t)

				service := w.service(w.failing(at, how, nil))
				if how == testkit.FailError {
					if _, err := service.Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
						t.Errorf("%s, step %d: undo: %v", name, at, err)
					}
					if got := w.library(t); !maps.Equal(got, full) {
						t.Errorf("%s, step %d: failed undo left %v", name, at, got)
					}
					if _, err := w.good().Undo(planned.ID); err != nil {
						t.Errorf("%s, step %d: second undo: %v", name, at, err)
					}
				} else {
					crash(t, func() { _, _ = service.Undo(planned.ID) })
					if err := w.good().Repair(); err != nil {
						t.Errorf("%s, crash %d at %d: repair: %v", name, how, at, err)
					}
				}
				if got := w.library(t); !maps.Equal(got, before) {
					t.Errorf("%s, step %d, %d: library differs: %v", name, at, how, got)
				}
				if state := w.state(t, planned.ID); state != model.StateUndone {
					t.Errorf("%s, step %d, %d: state %s", name, at, how, state)
				}
				if !w.inCatalogue(t, oldFolder) || w.inCatalogue(t, to) != (to == oldFolder) {
					t.Errorf("%s, step %d, %d: catalogue", name, at, how)
				}
			}
		}
	}
}

// The old album changed between preview and apply: nothing is done, not
// even the first step.
func TestReplaceChangedSincePreview(t *testing.T) {
	for name, edit := range map[string]func(t *testing.T, dir string){
		"a file more": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a file in a subfolder more": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "Scans", "front.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a file changed": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("changed"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a file less": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "notes.txt")); err != nil {
				t.Fatal(err)
			}
		},
		"the folder gone": func(t *testing.T, dir string) {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for target, to := range replaceTargets {
			w := newWorld(t)
			w.oldAlbum(t)
			planned := w.plannedReplace(t, to)
			edit(t, filepath.Join(w.folders[model.RootLibrary], oldFolder))
			library, trash := w.library(t), w.trash(t)

			if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
				t.Errorf("%s, %s: %v", name, target, err)
			}
			if got := w.library(t); !maps.Equal(got, library) {
				t.Errorf("%s, %s: library changed", name, target)
			}
			if got := w.trash(t); !maps.Equal(got, trash) {
				t.Errorf("%s, %s: trash changed", name, target)
			}
			if state := w.state(t, planned.ID); state != model.StatePlanned {
				t.Errorf("%s, %s: state %s", name, target, state)
			}
		}
	}
}

// An import that replaces one album may not go into the folder of another.
func TestReplaceNotIntoOtherAlbum(t *testing.T) {
	w := newWorld(t)
	w.oldAlbum(t)
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], newFolder, "01.flac"), model.Tags{"ALBUM": {"Other"}})

	planned, err := plan.Replace(w.imported(t, ".flac", "new", newFolder, true, model.ImagesKeep), oldFolder, w.held(t, oldFolder), replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.good().Preview(planned, model.OriginOwner)
	var taken *change.TakenError
	if !errors.Is(err, change.ErrTaken) || !errors.As(err, &taken) || taken.Folder != newFolder {
		t.Errorf("got %v", err)
	}
}

// A later change of the old folder or of the new one keeps the replacement
// from being taken back (A-02), whichever folder it is.
func TestReplaceUndoRefusesLater(t *testing.T) {
	w := newWorld(t)
	w.oldAlbum(t)
	replaced := w.plannedReplace(t, newFolder)
	if err := w.good().Apply(replaced.ID); err != nil {
		t.Fatal(err)
	}

	// Another album takes the place of the old one.
	later := w.plannedAs(t, ".flac", "again", oldFolder)
	if err := w.good().Apply(later.ID); err != nil {
		t.Fatal(err)
	}
	library := w.library(t)

	if _, err := w.good().Undo(replaced.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("got %v", err)
	}
	if got := w.library(t); !maps.Equal(got, library) {
		t.Error("library changed")
	}

	// Its own undo frees the replacement again.
	if _, err := w.good().Undo(later.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(replaced.ID); err != nil {
		t.Errorf("after the later one was taken back: %v", err)
	}
}

// The folder a replacement empties counts as busy while the change is
// unfinished, as the folder it writes does.
func TestReplaceBusyFolder(t *testing.T) {
	w := newWorld(t)
	w.oldAlbum(t)
	planned := w.plannedReplace(t, newFolder)

	crash(t, func() { _ = w.service(w.failing(oldFiles+1, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	changes := repos.NewChanges(w.db)
	for _, folder := range []string{oldFolder, newFolder} {
		if id, _, err := changes.FolderBusy(folder); err != nil || id != planned.ID {
			t.Errorf("%s: busy %d %v, want %d", folder, id, err, planned.ID)
		}
	}
}

// A file of someone else where the old album would come back: the undo
// stops before its first step, and the replacement stays applied.
func TestReplaceUndoForeignFile(t *testing.T) {
	for name, c := range map[string]struct {
		to   string
		want error
	}{
		"same folder":  {oldFolder, change.ErrChanged},
		"other folder": {newFolder, change.ErrOccupied},
	} {
		w := newWorld(t)
		w.oldAlbum(t)
		planned := w.plannedReplace(t, c.to)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(w.folders[model.RootLibrary], oldFolder), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.folders[model.RootLibrary], oldFolder, "foreign.txt"), []byte("not yours"), 0o644); err != nil {
			t.Fatal(err)
		}
		library, trash := w.library(t), w.trash(t)

		if _, err := w.good().Undo(planned.ID); !errors.Is(err, c.want) {
			t.Errorf("%s: undo: %v, want %v", name, err, c.want)
		}
		if got := w.library(t); !maps.Equal(got, library) {
			t.Errorf("%s: library changed: %v", name, got)
		}
		if got := w.trash(t); !maps.Equal(got, trash) {
			t.Errorf("%s: trash changed", name)
		}
		if state := w.state(t, planned.ID); state != model.StateApplied {
			t.Errorf("%s: state %s", name, state)
		}
	}
}

// The new cover is byte for byte the old one, in the same place: a crash
// after the last step still ends in "applied", and one in the undo in
// "undone", with no rollback.
func TestReplaceSameCover(t *testing.T) {
	setup := func() (world, model.Change) {
		w := newWorld(t)
		w.oldAlbum(t)
		cover := filepath.Join(w.folders[model.RootLibrary], oldFolder, "cover.jpg")
		if err := os.WriteFile(cover, []byte("picture"), 0o644); err != nil {
			t.Fatal(err)
		}
		return w, w.plannedReplace(t, oldFolder)
	}

	w, planned := setup()
	before := w.library(t)
	crash(t, func() { _ = w.service(w.failing(oldFiles+newFiles-1, testkit.FailCrashAfter, nil)).Apply(planned.ID) })
	if err := w.good().Repair(); err != nil {
		t.Fatal(err)
	}
	if state := w.state(t, planned.ID); state != model.StateApplied {
		t.Errorf("after a crash after the last step: %s, want applied", state)
	}

	// The undo's last step brings the old cover back over the new one.
	crash(t, func() { _, _ = w.service(w.failing(replaceSteps-1, testkit.FailCrashAfter, nil)).Undo(planned.ID) })
	if err := w.good().Repair(); err != nil {
		t.Fatal(err)
	}
	if state := w.state(t, planned.ID); state != model.StateUndone {
		t.Errorf("after a crash in the undo: %s, want undone", state)
	}
	if got := w.library(t); !maps.Equal(got, before) {
		t.Errorf("library differs after undo: %v", got)
	}
}

// A file that takes the place of another has another sound: the print of the
// old one does not hold for it (Z-06).
func TestReplaceKeepsNoPrint(t *testing.T) {
	w := newWorld(t)
	w.oldAlbum(t)
	dir := filepath.Join(w.folders[model.RootLibrary], oldFolder)
	const taken = "01.01.flac" // the name the import gives its first track
	if err := os.Rename(filepath.Join(dir, "01.flac"), filepath.Join(dir, taken)); err != nil {
		t.Fatal(err)
	}
	w.catalogue(t, oldFolder)
	file, err := scan.Stat(w.folders, model.Place{Root: model.RootLibrary, Rel: oldFolder + "/" + taken})
	if err != nil {
		t.Fatal(err)
	}
	old := model.AlbumFile{Folder: oldFolder, Name: taken, Size: file.Size, Changed: file.Changed}
	if err := repos.NewAlbums(w.db).SetPrint(old, time.Minute, []uint32{1}); err != nil {
		t.Fatal(err)
	}

	if err := w.good().Apply(w.plannedReplace(t, oldFolder).ID); err != nil {
		t.Fatal(err)
	}
	var holding int
	if err := w.db.QueryRow(`SELECT COUNT(*) FROM prints p JOIN files f
		ON f.folder = p.folder AND f.name = p.name AND f.size = p.size AND f.changed = p.changed`).Scan(&holding); err != nil || holding != 0 {
		t.Error("the old print holds for the new file:", holding, err)
	}
}
