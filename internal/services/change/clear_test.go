package change_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const (
	discFrom = "auto/Fog"
	// The kind of clearing that is discs.
	discKind = "disc folders and a rest"
	// The file of the folder no import knows.
	restFile = discFrom + "/booklet.txt"
)

// discs is an import of an album in disc folders with a cover, next to a
// file that stays; not stored.
func (w world) discs(t *testing.T) model.Change {
	t.Helper()
	var wishes []plan.Wish
	for disc := 1; disc <= 2; disc++ {
		rel := fmt.Sprintf("%s/CD%d/01.flac", discFrom, disc)
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], rel), model.Tags{"TITLE": {rel}})
		place := model.Place{Root: model.RootInbox, Rel: rel}
		wishes = append(wishes, plan.Wish{Track: model.Track{Place: place}, Sum: w.sum(t, place),
			Path: fmt.Sprintf("%s/%02d.01.flac", newFolder, disc), Tags: model.Tags{"ALBUM": {"Album"}}})
	}
	w.write(t, discFrom+"/cover.jpg", "picture")
	w.write(t, restFile, "mine")
	cover := model.Place{Root: model.RootInbox, Rel: discFrom + "/cover.jpg"}
	planned, err := plan.Import("Fog", wishes, []plan.Side{{From: cover, Sum: w.sum(t, cover), Path: newFolder + "/cover.jpg"}}, nil, model.ImagesKeep)
	if err != nil {
		t.Fatal(err)
	}
	return plan.Clear(planned, discFrom, replaceTime)
}

func (w world) sum(t *testing.T, place model.Place) string {
	t.Helper()
	sum, err := scan.SumAt(w.folders, place)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func (w world) inbox(t *testing.T) map[string]string {
	t.Helper()
	return below(testkit.Tree(t, w.folders[model.RootInbox]), w.folders[model.RootInbox])
}

// clearing are the kinds of import, each as a stored preview.
var clearing = map[string]func(t *testing.T, w world) model.Change{
	"plain": func(t *testing.T, w world) model.Change {
		return w.plannedWith(t, ".flac", "auto/new", newFolder, true)
	},
	discKind: func(t *testing.T, w world) model.Change {
		planned, err := w.good().Preview(w.discs(t), model.OriginOwner)
		if err != nil {
			t.Fatal(err)
		}
		return planned
	},
	"replace": func(t *testing.T, w world) model.Change {
		w.oldAlbum(t)
		return w.plannedReplace(t, newFolder)
	},
	"join": func(t *testing.T, w world) model.Change {
		w.halfAlbum(t)
		return w.plannedJoin(t)
	},
}

// snapshot is inbox and library, to compare.
type snapshot struct{ inbox, library map[string]string }

func (w world) snapshot(t *testing.T) snapshot {
	t.Helper()
	return snapshot{w.inbox(t), below(w.library(t), w.folders[model.RootLibrary])}
}

func (s snapshot) equal(o snapshot) bool {
	return maps.Equal(s.inbox, o.inbox) && maps.Equal(s.library, o.library)
}

// The originals leave the inbox for the trash after the last copy, byte for
// byte; what was not copied stays. Undo gives back both trees.
func TestImportClearsInbox(t *testing.T) {
	for name, plannedBy := range clearing {
		w := newWorld(t)
		planned := plannedBy(t, w)
		before := w.snapshot(t)
		copied, moved := map[model.Place]bool{}, 0
		for _, step := range planned.Steps {
			switch {
			case plan.Clearing(step):
				moved++
			case moved > 0:
				t.Errorf("%s: %s after an original left", name, step.To)
			case step.Kind == model.StepCopy:
				copied[step.From] = true
			}
		}
		if moved != len(copied) {
			t.Errorf("%s: %d originals leave, %d were copied", name, moved, len(copied))
		}

		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, step := range planned.Steps {
			if !plan.Clearing(step) {
				continue
			}
			if _, err := os.Stat(w.path(step.From)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: %s is still in the inbox", name, step.From)
			}
			if got := w.sum(t, step.To); got != step.FromSum {
				t.Errorf("%s: %s is not the original", name, step.To)
			}
		}
		if _, err := w.good().Undo(planned.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := w.snapshot(t); !got.equal(before) {
			t.Errorf("%s: after undo: %v", name, got)
		}
	}
}

// An error at any step leaves the inbox whole and the library as it was.
func TestClearErrorAtEveryStep(t *testing.T) {
	for name, plannedBy := range clearing {
		for at, steps := 0, 1; at < steps; at++ {
			w := newWorld(t)
			planned := plannedBy(t, w)
			steps = len(planned.Steps)
			before := w.snapshot(t)

			if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s, step %d: %v", name, at, err)
			}
			if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StateFailed {
				t.Errorf("%s, step %d: %s %v", name, at, w.state(t, planned.ID), got)
			}
		}
	}
}

// The crash tests take the import with the most kinds of steps; replace and
// join have their own (TestReplace..., TestJoin...).
var crashes = []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter}

// A crash before, during or after any step is repaired; the originals are
// gone and undo gives back both trees.
func TestClearCrashIsRepaired(t *testing.T) {
	plannedBy := clearing[discKind]
	for _, how := range crashes {
		for at, steps := 0, 1; at < steps; at++ {
			w := newWorld(t)
			planned := plannedBy(t, w)
			steps = len(planned.Steps)
			before := w.snapshot(t)
			what := fmt.Sprintf("crash %d at %d", how, at)

			crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("%s: state %s", what, state)
			}
			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Errorf("%s: undo: %v", what, err)
			}
			if got := w.snapshot(t); !got.equal(before) {
				t.Errorf("%s: after undo: %v", what, got)
			}
		}
	}
}

// The undo keeps the same promises: an error takes it back, a crash is
// repaired.
func TestClearUndoFailsAndCrashes(t *testing.T) {
	plannedBy := clearing[discKind]
	for _, how := range append([]testkit.FailHow{testkit.FailError}, crashes...) {
		for at, steps := 0, 1; at < steps; at++ {
			w := newWorld(t)
			planned := plannedBy(t, w)
			steps = len(planned.Steps)
			before := w.snapshot(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			full := w.snapshot(t)
			what := fmt.Sprintf("how %d at %d", how, at)

			service := w.service(w.failing(at, how, nil))
			if how == testkit.FailError {
				if _, err := service.Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
					t.Errorf("%s: %v", what, err)
				}
				if got := w.snapshot(t); !got.equal(full) {
					t.Errorf("%s: failed undo left %v", what, got)
				}
				if _, err := w.good().Undo(planned.ID); err != nil {
					t.Errorf("%s: second undo: %v", what, err)
				}
			} else {
				crash(t, func() { _, _ = service.Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Errorf("%s: repair: %v", what, err)
				}
			}
			if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StateUndone {
				t.Errorf("%s: %s %v", what, w.state(t, planned.ID), got)
			}
		}
	}
}

// Without its original, or with its place taken, an import is not taken
// back; nothing changes.
func TestClearUndoRefused(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(w world, moved model.Step) error
		want error
	}{
		"trash emptied":    {func(w world, moved model.Step) error { return os.Remove(w.path(moved.To)) }, change.ErrNoOriginal},
		"original changed": {func(w world, moved model.Step) error { return os.WriteFile(w.path(moved.To), []byte("x"), 0o644) }, change.ErrNoOriginal},
		"place taken": {func(w world, moved model.Step) error {
			if err := os.MkdirAll(filepath.Dir(w.path(moved.From)), 0o755); err != nil {
				return err
			}
			return os.WriteFile(w.path(moved.From), []byte("another"), 0o644)
		}, change.ErrBlocked},
	} {
		w := newWorld(t)
		planned := w.planned(t, ".flac")
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		if err := c.edit(w, planned.Steps[len(planned.Steps)-1]); err != nil {
			t.Fatal(err)
		}
		before, trash := w.snapshot(t), w.trash(t)

		if _, err := w.good().Undo(planned.ID); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if got := w.snapshot(t); !got.equal(before) || !maps.Equal(w.trash(t), trash) {
			t.Errorf("%s: files changed: %v", name, got)
		}
		if state := w.state(t, planned.ID); state != model.StateApplied {
			t.Errorf("%s: state %s", name, state)
		}
	}
}

// uncleared is the preview of an older Kontor: copies only.
func uncleared(c model.Change) model.Change {
	steps := []model.Step{}
	for _, step := range c.Steps {
		if !plan.Clearing(step) {
			steps = append(steps, step)
		}
	}
	c.Steps = steps
	return c
}

// A preview stored before imports cleared the inbox is not carried out; one
// that had begun is finished as it was, and taken back as before.
func TestImportFromBeforeClearing(t *testing.T) {
	w := newWorld(t)
	planned, err := w.good().Preview(uncleared(w.imported(t, ".flac", "new", newFolder, true, model.ImagesKeep)), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	before := w.snapshot(t)

	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrOutdated) {
		t.Errorf("apply: %v", err)
	}
	if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StatePlanned {
		t.Errorf("done by half: %v", got)
	}

	if _, err := w.db.Exec("UPDATE changes SET state = ? WHERE id = ?", model.StateRunning, planned.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Repair(); err != nil || w.state(t, planned.ID) != model.StateApplied {
		t.Fatalf("repair: %v", err)
	}
	if got := w.inbox(t); !maps.Equal(got, before.inbox) {
		t.Errorf("inbox: %v", got)
	}
	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.snapshot(t); !got.equal(before) {
		t.Errorf("after undo: %v", got)
	}
}

// Read-only, no original leaves the inbox.
func TestClearReadOnly(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	before := w.snapshot(t)

	if err := w.service(apply.New(w.folders, apply.ReadOnly)).Apply(planned.ID); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("got %v", err)
	}
	if got := w.snapshot(t); !got.equal(before) {
		t.Errorf("files changed: %v", got)
	}
}

// With the inbox on another file system than the trash no original can
// leave it: the import is refused before anything is copied, and stays a
// preview.
func TestClearOtherFileSystem(t *testing.T) {
	other, err := os.MkdirTemp("/dev/shm", "kontor-test-")
	if err != nil {
		t.Skip("no second file system")
	}
	defer os.RemoveAll(other)
	w := newWorld(t)
	w.folders[model.RootInbox] = other
	if err := w.adopt(); err != nil { // another folder is the inbox now
		t.Fatal(err)
	}
	planned := w.plannedWith(t, ".flac", "auto/new", newFolder, true)
	before := w.snapshot(t)

	if err := w.good().Apply(planned.ID); !errors.Is(err, syscall.EXDEV) {
		t.Errorf("apply: %v, want EXDEV", err)
	}
	if got := w.snapshot(t); !got.equal(before) {
		t.Errorf("something changed: %v", got)
	}
	if now, err := w.good().Get(planned.ID); err != nil || now.State != model.StatePlanned {
		t.Errorf("state %s %v, want planned", now.State, err)
	}
}

// A link cannot go to the trash: there it may lead nowhere, and neither
// it nor the import could be taken back. It is refused before anything is
// copied, at the preview and, if it came later, at the import.
func TestClearRefusesLink(t *testing.T) {
	w := newWorld(t)
	planned := w.discs(t)
	stored, err := w.good().Preview(planned, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	track := filepath.Join(w.folders[model.RootInbox], discFrom, "CD1/01.flac")
	target := filepath.Join(w.folders[model.RootInbox], "store.flac")
	if err := errors.Join(os.Rename(track, target), os.Symlink("../../../store.flac", track)); err != nil {
		t.Fatal(err)
	}
	before := w.snapshot(t)

	if _, err := w.good().Preview(planned, model.OriginOwner); !errors.Is(err, apply.ErrLink) {
		t.Errorf("preview: %v, want ErrLink", err)
	}
	if err := w.good().Apply(stored.ID); !errors.Is(err, apply.ErrLink) {
		t.Errorf("apply: %v, want ErrLink", err)
	}
	if state := w.state(t, stored.ID); state != model.StatePlanned {
		t.Errorf("state %s, want planned", state)
	}
	if got := w.snapshot(t); !got.equal(before) {
		t.Errorf("something changed: %v", got)
	}
}

// cuttingWriter cuts each cover it copied short and says nothing.
type cuttingWriter struct {
	*apply.Writer
	library string
}

func (c cuttingWriter) Do(step model.Step) error {
	if err := c.Writer.Do(step); err != nil || step.Kind != model.StepCopy || !model.IsCover(step.To.Rel) {
		return err
	}
	return os.Truncate(filepath.Join(c.library, step.To.Rel), 3)
}

// A copy without new tags must be the original byte for byte, or no
// original leaves the inbox.
func TestClearChecksPlainCopies(t *testing.T) {
	w := newWorld(t)
	planned := clearing[discKind](t, w)
	before := w.snapshot(t)

	cutting := cuttingWriter{Writer: apply.New(w.folders, apply.Writable), library: w.folders[model.RootLibrary]}
	if err := w.service(cutting).Apply(planned.ID); !errors.Is(err, change.ErrCopy) {
		t.Errorf("apply: %v, want ErrCopy", err)
	}
	if state := w.state(t, planned.ID); state != model.StateFailed {
		t.Errorf("state %s, want failed", state)
	}
	if got := w.snapshot(t); !got.equal(before) {
		t.Errorf("not taken back: %v", got)
	}
}

// linkingWriter puts a link in the place of an original after the first
// copy, as another program might.
type linkingWriter struct {
	*apply.Writer
	track, target string
	done          bool
}

func (l *linkingWriter) Do(step model.Step) error {
	err := l.Writer.Do(step)
	if l.done || err != nil {
		return err
	}
	l.done = true
	return errors.Join(os.Rename(l.track, l.target), os.Symlink(l.target, l.track))
}

// A link that came during the import stops it, but not the way back.
func TestClearLinkDuringImport(t *testing.T) {
	w := newWorld(t)
	planned := clearing[discKind](t, w)
	library := below(w.library(t), w.folders[model.RootLibrary])
	inbox := w.folders[model.RootInbox]
	writer := &linkingWriter{Writer: apply.New(w.folders, apply.Writable), track: filepath.Join(inbox, discFrom, "CD1/01.flac"), target: filepath.Join(inbox, "store.flac")}

	if err := w.service(writer).Apply(planned.ID); !errors.Is(err, apply.ErrLink) {
		t.Errorf("apply: %v, want ErrLink", err)
	}
	if state := w.state(t, planned.ID); state != model.StateFailed {
		t.Errorf("state %s, want failed", state)
	}
	if got := below(w.library(t), w.folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("library not as before: %v", got)
	}
}

// A link that leads out of the folders cannot even be looked at: the
// import is stuck until the owner removed it, then it is taken back.
func TestClearLinkOutside(t *testing.T) {
	w := newWorld(t)
	planned := clearing[discKind](t, w)
	track := filepath.Join(w.folders[model.RootInbox], discFrom, "CD1/01.flac")
	outside := filepath.Join(t.TempDir(), "store.flac")
	writer := &linkingWriter{Writer: apply.New(w.folders, apply.Writable), track: track, target: outside}

	if err := w.service(writer).Apply(planned.ID); err == nil {
		t.Error("applied")
	}
	if state := w.state(t, planned.ID); state != model.StateStuck {
		t.Fatalf("state %s, want stuck", state)
	}
	if err := errors.Join(os.Remove(track), os.Rename(outside, track)); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Retry(planned.ID); err != nil {
		t.Fatal(err)
	}
	if state := w.state(t, planned.ID); state != model.StateFailed {
		t.Errorf("state %s, want failed", state)
	}
}
