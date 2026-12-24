package change_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const (
	shelfFolder = "preview/Album"
	// Two titles, the cover, and a file in a subfolder.
	shelfSteps = 4
)

// shelf makes the folder in preview, with the lanes, and returns the tree
// of the inbox.
func (w world) shelf(t *testing.T) map[string]string {
	t.Helper()
	testkit.Album(t, w.folders, shelfFolder, ".flac", 2)
	inbox := w.folders[model.RootInbox]
	if err := os.MkdirAll(filepath.Join(inbox, shelfFolder, "Scans"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inbox, shelfFolder, "Scans", "back.txt"), []byte("scan"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, lane := range []string{"auto", "bootleg"} {
		if err := os.MkdirAll(filepath.Join(inbox, lane), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return testkit.Tree(t, inbox)
}

// plannedShelve stores the planned move of the folder to place.
func (w world) plannedShelve(t *testing.T, to model.Place) model.Change {
	t.Helper()
	return w.plannedShelveOf(t, shelfFolder, to)
}

// plannedShelveOf is plannedShelve for another folder.
func (w world) plannedShelveOf(t *testing.T, folder string, to model.Place) model.Change {
	t.Helper()
	names, err := scan.Names(w.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		t.Fatal(err)
	}
	var held []plan.Held
	for _, name := range names {
		sum, err := scan.SumAt(w.folders, model.Place{Root: model.RootInbox, Rel: folder + "/" + name})
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, plan.Held{Name: name, Sum: sum})
	}
	planned, err := plan.Shelve(folder, held, to)
	if err != nil {
		t.Fatal(err)
	}
	if planned, err = w.good().Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	return planned
}

// targets are the two places a folder is shelved to.
func targets() map[string]model.Place {
	return map[string]model.Place{
		"lane":  plan.InLane(shelfFolder, "bootleg"),
		"trash": plan.InTrash(shelfFolder, time.Date(2026, 12, 22, 3, 4, 5, 0, time.UTC)),
	}
}

// Only a book that moves takes the rights of its folders along: in the inbox a
// new folder is Kontor's own, as any it makes.
func TestShelveOwnRights(t *testing.T) {
	w := newWorld(t)
	w.shelf(t)
	if err := os.Chmod(filepath.Join(w.folders[model.RootInbox], shelfFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	to := targets()["lane"]
	if err := w.good().Apply(w.plannedShelve(t, to).ID); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(w.path(to)); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("%v %v", info.Mode(), err)
	}
}

// A moved or deleted folder is where the plan says, with every file; undo
// gives back the same tree, and the library is not touched.
func TestShelveAndUndo(t *testing.T) {
	for name, to := range targets() {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			inbox := w.shelf(t)
			library, trash := w.library(t), testkit.Tree(t, w.folders[model.RootTrash])
			planned := w.plannedShelve(t, to)
			if len(planned.Steps) != shelfSteps {
				t.Fatalf("%d steps", len(planned.Steps))
			}

			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			moved := filepath.Join(w.folders[to.Root], to.Rel, "Scans", "back.txt")
			if got, err := os.ReadFile(moved); err != nil || string(got) != "scan" {
				t.Errorf("file in the subfolder: %q %v", got, err)
			}
			if _, err := os.Stat(filepath.Join(w.folders[model.RootInbox], shelfFolder)); err == nil {
				t.Error("the folder is still there")
			}
			if _, err := os.Stat(filepath.Join(w.folders[model.RootInbox], "preview")); err != nil {
				t.Errorf("the lane is gone: %v", err)
			}
			if got := w.library(t); !maps.Equal(got, library) {
				t.Errorf("the library changed: %v", got)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("state %s", state)
			}

			undone, err := w.good().Undo(planned.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
				t.Errorf("inbox differs after undo: %v", got)
			}
			if got := testkit.Tree(t, w.folders[model.RootTrash]); !maps.Equal(got, trash) {
				t.Errorf("trash differs after undo: %v", got)
			}
			if got := w.library(t); !maps.Equal(got, library) {
				t.Errorf("the library changed by undo: %v", got)
			}
			if w.state(t, planned.ID) != model.StateUndone || w.state(t, undone.ID) != model.StateApplied {
				t.Errorf("states %s, %s", w.state(t, planned.ID), w.state(t, undone.ID))
			}
		})
	}
}

// An error at any step takes all back.
func TestShelveErrorAtEveryStep(t *testing.T) {
	for name, to := range targets() {
		for at := range shelfSteps {
			w := newWorld(t)
			inbox := w.shelf(t)
			trash := testkit.Tree(t, w.folders[model.RootTrash])
			planned := w.plannedShelve(t, to)

			failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at}
			if err := w.service(failing).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s at %d: %v", name, at, err)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) || w.state(t, planned.ID) != model.StateFailed {
				t.Errorf("%s at %d: not taken back: %v", name, at, got)
			}
			if got := testkit.Tree(t, w.folders[model.RootTrash]); !maps.Equal(got, trash) {
				t.Errorf("%s at %d: trash differs: %v", name, at, got)
			}
		}
	}
}

// A crash before, during and after any step is repaired; undo then gives
// the old inbox.
func TestShelveCrashAtEveryStep(t *testing.T) {
	for name, to := range targets() {
		for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
			for at := range shelfSteps {
				w := newWorld(t)
				inbox := w.shelf(t)
				planned := w.plannedShelve(t, to)

				failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
				crash(t, func() { _ = w.service(failing).Apply(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: crash %d at %d: %v", name, how, at, err)
				}
				if state := w.state(t, planned.ID); state != model.StateApplied {
					t.Errorf("%s: crash %d at %d: state %s", name, how, at, state)
				}
				target := testkit.Tree(t, filepath.Join(w.folders[to.Root], to.Rel))
				if files := countFiles(target); files != shelfSteps {
					t.Errorf("%s: crash %d at %d: %d files at the target: %v", name, how, at, files, target)
				}

				if _, err := w.good().Undo(planned.ID); err != nil {
					t.Errorf("%s: crash %d at %d: undo: %v", name, how, at, err)
				}
				if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
					t.Errorf("%s: crash %d at %d: inbox differs after undo", name, how, at)
				}
			}
		}
	}
}

func countFiles(tree map[string]string) int {
	n := 0
	for _, kind := range tree {
		if kind != "folder" {
			n++
		}
	}
	return n
}

// A folder of the same name in the target lane stops the change before
// any step, and it is not stored.
func TestShelveTargetTaken(t *testing.T) {
	w := newWorld(t)
	w.shelf(t)
	other := filepath.Join(w.folders[model.RootInbox], "bootleg", "Album")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "else.txt"), []byte("else"), 0o644); err != nil {
		t.Fatal(err)
	}
	inbox := testkit.Tree(t, w.folders[model.RootInbox])

	names, err := scan.Names(w.folders, model.Place{Root: model.RootInbox, Rel: shelfFolder})
	if err != nil {
		t.Fatal(err)
	}
	var held []plan.Held
	for _, name := range names {
		held = append(held, plan.Held{Name: name, Sum: "x"})
	}
	planned, err := plan.Shelve(shelfFolder, held, plan.InLane(shelfFolder, "bootleg"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.good().Preview(planned, model.OriginOwner); !errors.Is(err, change.ErrOccupied) {
		t.Errorf("preview: %v, want ErrOccupied", err)
	}
	if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
		t.Errorf("inbox changed: %v", got)
	}
	if list, err := w.good().List(10); err != nil || len(list) != 0 {
		t.Errorf("changes stored: %v %v", list, err)
	}
}

// A file that changed since the plan stops the move before any step.
func TestShelveRefusesChangedFile(t *testing.T) {
	w := newWorld(t)
	inbox := w.shelf(t)
	planned := w.plannedShelve(t, plan.InLane(shelfFolder, "bootleg"))
	if err := os.WriteFile(filepath.Join(w.folders[model.RootInbox], shelfFolder, "cover.jpg"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("apply: %v, want ErrChanged", err)
	}
	got := testkit.Tree(t, w.folders[model.RootInbox])
	for path := range inbox {
		if _, ok := got[path]; !ok || len(got) != len(inbox) {
			t.Errorf("%s moved: %v", path, got)
		}
	}
}

// An error at any step of the undo takes it back: the folder stays where
// the change put it.
func TestShelveUndoErrorAtEveryStep(t *testing.T) {
	for name, to := range targets() {
		for at := range shelfSteps {
			w := newWorld(t)
			w.shelf(t)
			planned := w.plannedShelve(t, to)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			moved := testkit.Tree(t, w.folders[model.RootInbox])
			trash := testkit.Tree(t, w.folders[model.RootTrash])

			failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at}
			if _, err := w.service(failing).Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s at %d: %v", name, at, err)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, moved) {
				t.Errorf("%s at %d: inbox differs: %v", name, at, got)
			}
			if got := testkit.Tree(t, w.folders[model.RootTrash]); !maps.Equal(got, trash) {
				t.Errorf("%s at %d: trash differs: %v", name, at, got)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("%s at %d: the change is %s, want applied", name, at, state)
			}
		}
	}
}

// A crash before, during and after any step of the undo is repaired: the
// folder is back as it was, and the change counts as undone.
func TestShelveUndoCrashAtEveryStep(t *testing.T) {
	for name, to := range targets() {
		for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
			for at := range shelfSteps {
				w := newWorld(t)
				inbox := w.shelf(t)
				trash := testkit.Tree(t, w.folders[model.RootTrash])
				planned := w.plannedShelve(t, to)
				if err := w.good().Apply(planned.ID); err != nil {
					t.Fatal(err)
				}

				failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
				crash(t, func() { _, _ = w.service(failing).Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: crash %d at %d: %v", name, how, at, err)
				}
				if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
					t.Errorf("%s: crash %d at %d: inbox differs: %v", name, how, at, got)
				}
				if got := testkit.Tree(t, w.folders[model.RootTrash]); !maps.Equal(got, trash) {
					t.Errorf("%s: crash %d at %d: trash differs: %v", name, how, at, got)
				}
				if state := w.state(t, planned.ID); state != model.StateUndone {
					t.Errorf("%s: crash %d at %d: the change is %s, want undone", name, how, at, state)
				}
			}
		}
	}
}

// Another album took the old place: the undo stops before any step and
// leaves both folders as they are.
func TestShelveUndoRefusesTakenPlace(t *testing.T) {
	w := newWorld(t)
	w.shelf(t)
	planned := w.plannedShelve(t, plan.InLane(shelfFolder, "bootleg"))
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	newer := filepath.Join(w.folders[model.RootInbox], shelfFolder)
	if err := os.MkdirAll(newer, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newer, "other.flac"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	inbox := testkit.Tree(t, w.folders[model.RootInbox])

	if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrOccupied) {
		t.Errorf("undo: %v, want ErrOccupied", err)
	}
	if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
		t.Errorf("inbox changed: %v", got)
	}
	if state := w.state(t, planned.ID); state != model.StateApplied {
		t.Errorf("state %s, want applied", state)
	}
}

// An album put where an imported one was thrown away is another album:
// its import is not held back by the first one's.
func TestShelveFreesTheOldImport(t *testing.T) {
	w := newWorld(t)
	first := w.plannedAs(t, ".flac", "new", "A/[2018] One")
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}
	thrown := w.plannedShelveOf(t, "new", plan.InTrash("new", time.Date(2026, 12, 22, 3, 4, 5, 0, time.UTC)))
	if err := w.good().Apply(thrown.ID); err != nil {
		t.Fatal(err)
	}

	// Another album in the same place, to the same library folder as the
	// first, which stays: only "once" could tell them apart.
	second := w.plannedAs(t, ".flac", "new", "B/[2018] Two")
	if err := w.good().Apply(second.ID); err != nil {
		t.Errorf("the second album: %v", err)
	}
	// Its originals left the inbox too: nothing there was tried.
	if id, _, err := repos.NewChanges(w.db).Tried("new"); err != nil || id != 0 {
		t.Errorf("tried %d %v, want none", id, err)
	}
}
