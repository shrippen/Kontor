package change_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// Undo writes nothing into the empty mount point of an unplugged backup.
func TestUndoBackupUnmounted(t *testing.T) {
	w := newBackup(t)
	before := w.originals(t)
	planned := w.retirement(t, "Fog")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}

	w.unplug(t)
	if _, err := w.good().Undo(planned.ID); err == nil {
		t.Error("no error")
	}
	if came := w.came(t); came != 0 || w.retiredFiles(t, planned) != len(planned.Steps) {
		t.Errorf("%d in the empty folder, %d in the trash", came, w.retiredFiles(t, planned))
	}
	if state := w.state(t, planned.ID); state != model.StateApplied || w.newest(t).ID != planned.ID {
		t.Errorf("state %s, newest %d", state, w.newest(t).ID)
	}

	w.plug(t)
	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.originals(t); !maps.Equal(got, before) {
		t.Errorf("%v", got)
	}
}

// marked says whether backup has its lasting mark.
func (w world) marked(t *testing.T) bool {
	t.Helper()
	_, err := os.Lstat(w.lasting())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func (w world) lasting() string {
	return filepath.Join(w.folders[model.RootBackup], lastingMark)
}

// The mark comes with the first retirement whose files are as previewed, and
// with nothing before.
func TestBackupLaidByRetiring(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Fog")
	if w.marked(t) {
		t.Fatal("laid by the preview")
	}
	w.unplug(t)
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("unmounted: %v", err)
	}
	if w.came(t) != 0 {
		t.Error("written into the empty folder")
	}
	w.plug(t)
	if err := w.service(apply.New(w.folders, apply.ReadOnly)).Apply(planned.ID); !errors.Is(err, apply.ErrReadOnly) || w.marked(t) {
		t.Errorf("read-only: %v, marked %v", err, w.marked(t))
	}
	if _, err := apply.New(w.folders, apply.ReadOnly).MarkBackup(); !errors.Is(err, apply.ErrReadOnly) || w.marked(t) {
		t.Errorf("read-only writer: %v, marked %v", err, w.marked(t))
	}

	w.keep(t, "Fog/new.mp3", "came since")
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) || w.marked(t) {
		t.Errorf("changed: %v, marked %v", err, w.marked(t))
	}
	if err := w.good().Apply(w.retirement(t, "Fog").ID); err != nil || !w.marked(t) {
		t.Errorf("%v, marked %v", err, w.marked(t))
	}
}

// Without the mark, removed by hand or never laid, nothing comes back; the error
// names the file, and each way it names works.
func TestBackupMarkLost(t *testing.T) {
	for name, restore := range map[string]func(t *testing.T, w world){
		"another original goes": func(t *testing.T, w world) {
			if err := w.good().Apply(w.retirement(t, "Sea").ID); err != nil {
				t.Fatal(err)
			}
		},
		"made by hand": func(t *testing.T, w world) {
			if err := os.WriteFile(w.lasting(), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		w := newBackup(t)
		planned := w.retirement(t, "Fog")
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(w.lasting()); err != nil {
			t.Fatal(err)
		}
		before := w.originals(t)
		_, err := w.good().Undo(planned.ID)
		if err == nil || !strings.HasSuffix(err.Error(), "the empty file "+w.lasting()) {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.originals(t); !maps.Equal(got, before) || w.marked(t) || w.newest(t).ID != planned.ID {
			t.Errorf("%s: %v", name, got)
		}

		restore(t, w)
		if _, err := w.good().Undo(planned.ID); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// With the last original gone only the mark is left, and undo still goes.
func TestUndoIntoEmptyBackup(t *testing.T) {
	w := newBackup(t)
	before := w.originals(t)
	var last model.Change
	for _, entry := range []string{"Fog", "Sea", "Rain.mp3"} {
		last = w.retirement(t, entry)
		if err := w.good().Apply(last.ID); err != nil {
			t.Fatalf("%s: %v", entry, err)
		}
	}
	if _, err := w.good().Undo(last.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.originals(t); got["/Rain.mp3"] != before["/Rain.mp3"] {
		t.Errorf("%v", got)
	}
}

// An open change waits for the mark, then goes on.
func TestRepairNeedsBackupMark(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Fog")
	crash(t, func() { _ = w.service(w.failing(1, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	if err := os.Remove(w.lasting()); err != nil {
		t.Fatal(err)
	}
	before := w.originals(t)
	err := w.good().Repair()
	if err == nil || !strings.HasSuffix(err.Error(), "the empty file "+w.lasting()) {
		t.Errorf("%v", err)
	}
	if got := w.originals(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateRunning {
		t.Errorf("%s, %v", w.state(t, planned.ID), got)
	}
	if err := os.WriteFile(w.lasting(), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Repair(); err != nil || w.retiredFiles(t, planned) != len(planned.Steps) {
		t.Errorf("%v, %d in the trash", err, w.retiredFiles(t, planned))
	}
}

// A crash between the marks and the first step leaves a planned change that goes
// on as any other.
func TestCrashAfterBackupMark(t *testing.T) {
	w := newBackup(t)
	before := w.originals(t)
	planned := w.retirement(t, "Fog")
	crash(t, func() { _ = w.service(&crashingMark{w.writer()}).Apply(planned.ID) })
	if !w.marked(t) || w.state(t, planned.ID) != model.StatePlanned {
		t.Fatalf("marked %v, %s", w.marked(t), w.state(t, planned.ID))
	}
	if err := w.good().Repair(); err != nil {
		t.Fatal(err)
	}
	// The mark of the change stays until it, or the next one, is over.
	got := w.originals(t)
	delete(got, fmt.Sprintf("/%sopen-%d", model.OwnPrefix, planned.ID))
	if !maps.Equal(got, before) {
		t.Errorf("%v", got)
	}
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
}

// crashingMark dies once the marks are laid.
type crashingMark struct{ change.Writer }

func (c *crashingMark) MarkOpen(id int64) error {
	if err := c.Writer.MarkOpen(id); err != nil {
		return err
	}
	panic(testkit.Crash)
}

// Two libraries share backup and its one mark.
func TestBackupMarkOfTwoLibraries(t *testing.T) {
	w := newBackup(t)
	first := w.retirement(t, "Fog")
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}
	// Another library of audiobooks: its own folders and trash, the same backup.
	other := world{db: w.db, of: "plays", imports: w.imports, folders: maps.Clone(w.folders)}
	other.folders[model.RootLibrary], other.folders[model.RootTrash] = t.TempDir(), t.TempDir()
	if err := other.adopt(); err != nil {
		t.Fatal(err)
	}
	second := other.retirement(t, "Sea")
	if err := other.good().Apply(second.ID); err != nil {
		t.Fatal(err)
	}
	w.unplug(t)
	for _, c := range []struct {
		of world
		id int64
	}{{w, first.ID}, {other, second.ID}} {
		if _, err := c.of.good().Undo(c.id); err == nil {
			t.Errorf("%d: undone into the empty folder", c.id)
		}
	}
	w.plug(t)
	if _, err := other.good().Undo(second.ID); err != nil {
		t.Error(err)
	}
	if _, err := w.good().Undo(first.ID); err != nil {
		t.Error(err)
	}
}

// An undo that was stored and is applied later, as by "kontor apply", asks too.
func TestApplyUndoBackupUnmounted(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Fog")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	done, err := w.good().Get(planned.ID)
	if err != nil {
		t.Fatal(err)
	}
	undo, err := w.good().Preview(plan.Reverse(done), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}

	w.unplug(t)
	if err := w.good().Apply(undo.ID); err == nil {
		t.Error("no error")
	}
	if w.came(t) != 0 || w.state(t, undo.ID) != model.StatePlanned {
		t.Errorf("%d in the empty folder, %s", w.came(t), w.state(t, undo.ID))
	}
}

// noWriting takes the right to write a file; the test is skipped where rights do
// not hold, as for root.
func noWriting(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err == nil {
		file.Close()
		t.Skip("rights do not hold here, as for root")
	}
}

// Marks made by hand may belong to another user: what is there is not written.
func TestBackupMarkByHand(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Fog")
	for _, mark := range []string{w.lasting(), w.openMarkOf(planned.ID)} {
		if err := os.WriteFile(mark, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		noWriting(t, mark)
	}
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
}

// A mark that is a link counts as there: what it leads to is not emptied, and
// nothing is made where it leads.
func TestBackupMarkLinked(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(outside, []byte("not Kontor's"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"Fog/cover.jpg", "none", "../none", outside} {
		w := newBackup(t)
		planned := w.retirement(t, "Sea")
		for _, mark := range []string{w.lasting(), w.openMarkOf(planned.ID)} {
			if err := os.Symlink(target, mark); err != nil {
				t.Fatal(err)
			}
		}
		cover := model.Place{Root: model.RootBackup, Rel: "Fog/cover.jpg"}
		before := w.sum(t, cover)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		if w.sum(t, cover) != before {
			t.Errorf("%s: the cover was written", target)
		}
		if data, err := os.ReadFile(outside); err != nil || string(data) != "not Kontor's" {
			t.Errorf("%s: written outside: %q %v", target, data, err)
		}
		for _, made := range []string{"none", "../none"} {
			if _, err := os.Lstat(filepath.Join(w.folders[model.RootBackup], made)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s: made %s: %v", target, made, err)
			}
		}
		if _, err := w.good().Undo(planned.ID); err != nil {
			t.Errorf("%s: undo: %v", target, err)
		}
	}
}

func (w world) openMarkOf(id int64) string {
	return filepath.Join(w.folders[model.RootBackup], fmt.Sprintf("%sopen-%d", model.OwnPrefix, id))
}

// onMark has something happen right before or after the lasting mark is laid.
type onMark struct {
	change.Writer
	before, after func()
}

func (m *onMark) MarkBackup() (bool, error) {
	if m.before != nil {
		m.before()
	}
	laid, err := m.Writer.MarkBackup()
	if m.after != nil {
		m.after()
	}
	return laid, err
}

// Backup goes between the look at the files and the mark: the mark does not stay
// in the empty mount point.
func TestBackupGoneAtMark(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Sea")
	writer := &onMark{Writer: w.writer(), before: func() { w.unplug(t) }}
	if err := w.service(writer).Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("%v", err)
	}
	if w.came(t) != 0 || w.state(t, planned.ID) != model.StatePlanned {
		t.Errorf("%d in the empty folder, %s", w.came(t), w.state(t, planned.ID))
	}
}

// The mark is there, but laying it failed all the same: it goes again.
func TestBackupMarkUnsure(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Sea")
	writer := &unsureMark{Writer: w.writer()}
	if err := w.service(writer).Apply(planned.ID); !errors.Is(err, syscall.EIO) || w.marked(t) {
		t.Errorf("%v, marked %v", err, w.marked(t))
	}
}

// unsureMark lays the mark, but the disk does not confirm it.
type unsureMark struct{ change.Writer }

func (u *unsureMark) MarkBackup() (bool, error) {
	laid, err := u.Writer.MarkBackup()
	return laid, errors.Join(err, syscall.EIO)
}

// A mark that was there stays, whatever becomes of the change.
func TestBackupMarkStays(t *testing.T) {
	w := newBackup(t)
	if err := os.WriteFile(w.lasting(), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	planned := w.retirement(t, "Fog")
	writer := &onMark{Writer: w.writer(), after: func() { w.keep(t, "Fog/new.mp3", "came meanwhile") }}
	if err := w.service(writer).Apply(planned.ID); !errors.Is(err, change.ErrChanged) || !w.marked(t) {
		t.Errorf("%v, marked %v", err, w.marked(t))
	}
}

// A copy of the disk has the lasting mark, but not that of the open change.
func TestBackupCopiedDisk(t *testing.T) {
	w := newBackup(t)
	if err := w.good().Apply(w.retirement(t, "Sea").ID); err != nil {
		t.Fatal(err)
	}
	dir := w.folders[model.RootBackup]
	spare := filepath.Join(t.TempDir(), "spare")
	// cp, as os.CopyFS refuses a name that is no UTF-8.
	if err := exec.Command("cp", "-a", dir, spare).Run(); err != nil {
		t.Fatal(err)
	}

	planned := w.retirement(t, "Fog")
	crash(t, func() { _ = w.service(w.failing(1, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	if err := errors.Join(os.Rename(dir, dir+".away"), os.Rename(spare, dir)); err != nil {
		t.Fatal(err)
	}
	before := w.originals(t)
	err := w.good().Repair()
	if err == nil || !strings.HasSuffix(err.Error(), "the empty file "+w.openMarkOf(planned.ID)) {
		t.Errorf("%v", err)
	}
	if got := w.originals(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateRunning {
		t.Errorf("%s, %v", w.state(t, planned.ID), got)
	}

	w.plug(t)
	if err := w.good().Repair(); err != nil || w.retiredFiles(t, planned) != len(planned.Steps) {
		t.Errorf("%v, %d in the trash", err, w.retiredFiles(t, planned))
	}
}
