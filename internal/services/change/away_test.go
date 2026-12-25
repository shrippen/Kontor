package change_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// swappingWriter has something happen right before one step.
type swappingWriter struct {
	change.Writer
	before int
	swap   func()
	count  int
}

func (s *swappingWriter) Do(step model.Step) error {
	if s.count == s.before {
		s.swap()
	}
	s.count++
	return s.Writer.Do(step)
}

// unplug puts an empty folder where backup was, as an empty mount point does.
func (w world) unplug(t *testing.T) {
	t.Helper()
	dir := w.folders[model.RootBackup]
	if err := errors.Join(os.Rename(dir, dir+".away"), os.Mkdir(dir, 0o755)); err != nil {
		t.Fatal(err)
	}
}

// plug puts backup back.
func (w world) plug(t *testing.T) {
	t.Helper()
	dir := w.folders[model.RootBackup]
	if err := errors.Join(os.RemoveAll(dir), os.Rename(dir+".away", dir)); err != nil {
		t.Fatal(err)
	}
}

// came counts the files in backup.
func (w world) came(t *testing.T) (n int) {
	t.Helper()
	for _, sum := range testkit.Tree(t, w.folders[model.RootBackup]) {
		if sum != "folder" {
			n++
		}
	}
	return n
}

func (w world) newest(t *testing.T) model.Change {
	t.Helper()
	list, err := w.good().List(1)
	if err != nil {
		t.Fatal(err)
	}
	return list[0]
}

// Backup goes away while an undo runs, right before the second file: only that
// one lands in the empty folder, and the undo stays open.
func TestBackupGoneDuringUndo(t *testing.T) {
	for entry, files := range map[string]int{"Two": 2, "Fog": len(original)} {
		w := newBackup(t)
		w.keep(t, "Two/1.mp3", "one")
		w.keep(t, "Two/2.mp3", "two")
		planned := w.retirement(t, entry)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}

		writer := &swappingWriter{Writer: apply.New(w.folders, apply.Writable), before: 1, swap: func() { w.unplug(t) }}
		_, err := w.service(writer).Undo(planned.ID)
		mark := filepath.Join(w.folders[model.RootBackup], fmt.Sprintf("%sopen-%d", model.OwnPrefix, w.newest(t).ID))
		if err == nil || !strings.HasSuffix(err.Error(), "the empty file "+mark) {
			t.Errorf("%s: %v", entry, err)
		}
		if state := w.newest(t).State; state != model.StateRunning {
			t.Errorf("%s: state %s", entry, state)
		}
		if came, left := w.came(t), w.retiredFiles(t, planned); came != 1 || left != files-2 {
			t.Errorf("%s: %d in the empty folder, %d in the trash", entry, came, left)
		}
	}
}

// jammedWriter fails one step and puts a file where an earlier one came from, so
// that the change cannot be taken back.
type jammedWriter struct {
	change.Writer
	at    int
	jam   func()
	count int
}

func (j *jammedWriter) Do(step model.Step) error {
	n := j.count
	j.count++
	if n == j.at {
		j.jam()
		return testkit.ErrFail
	}
	return j.Writer.Do(step)
}

// stuck is a retirement of "Fog" that is stuck, and what frees it.
func (w world) stuck(t *testing.T) (id int64, free func()) {
	t.Helper()
	planned := w.retirement(t, "Fog")
	from := filepath.Join(w.folders[model.RootBackup], planned.Steps[0].From.Rel)
	writer := &jammedWriter{Writer: w.writer(), at: 1, jam: func() {
		if err := errors.Join(os.MkdirAll(filepath.Dir(from), 0o755), os.WriteFile(from, []byte("in the way"), 0o644)); err != nil {
			t.Fatal(err)
		}
	}}
	if err := w.service(writer).Apply(planned.ID); err == nil || w.state(t, planned.ID) != model.StateStuck {
		t.Fatalf("not stuck: %v, %s", err, w.state(t, planned.ID))
	}
	return planned.ID, func() {
		if err := os.Remove(from); err != nil {
			t.Fatal(err)
		}
	}
}

// A retry without backup takes nothing back.
func TestBackupGoneAtRetry(t *testing.T) {
	w := newBackup(t)
	id, free := w.stuck(t)
	free()
	w.unplug(t)
	if err := w.good().Retry(id); err == nil {
		t.Error("no error")
	}
	if state, came := w.state(t, id), w.came(t); state != model.StateStuck || came != 0 {
		t.Errorf("%s, %d in the empty folder", state, came)
	}
	w.plug(t)
	if err := w.good().Retry(id); err != nil || w.state(t, id) != model.StateFailed {
		t.Errorf("with backup: %v, %s", err, w.state(t, id))
	}
}

// Backup goes away while a change is taken back: nothing more moves, and it
// stays open, also when that was the last step.
func TestBackupGoneTakingBack(t *testing.T) {
	for name, c := range map[string]struct{ done, before int }{
		"between two": {done: 3, before: 1},
		"at the last": {done: 1, before: 0},
	} {
		w := newBackup(t)
		planned := w.retirement(t, "Fog")
		back := &swappingWriter{Writer: w.writer(), before: c.before, swap: func() { w.unplug(t) }}
		// The step after those done fails; from then on Do takes them back.
		writer := &failingOnce{Writer: w.writer(), at: c.done, then: back}
		if err := w.service(writer).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("%s: %v", name, err)
		}
		if state := w.state(t, planned.ID); state != model.StateReverting {
			t.Errorf("%s: state %s", name, state)
		}
		if came, left := w.came(t), w.retiredFiles(t, planned); came != 1 || left != c.done-c.before-1 {
			t.Errorf("%s: %d in the empty folder, %d in the trash", name, came, left)
		}
	}
}

// failingOnce fails one step; what comes after it goes to then.
type failingOnce struct {
	change.Writer
	at     int
	then   change.Writer
	count  int
	failed bool
}

func (f *failingOnce) Do(step model.Step) error {
	if f.failed {
		return f.then.Do(step)
	}
	if f.count == f.at {
		f.failed = true
		return testkit.ErrFail
	}
	f.count++
	return f.Writer.Do(step)
}

// markWriter lets a test stand at the mark of a change.
type markWriter struct {
	change.Writer
	mark   error
	unmark func(id int64)
}

func (m *markWriter) MarkOpen(id int64) error {
	if m.mark != nil {
		return m.mark
	}
	return m.Writer.MarkOpen(id)
}

func (m *markWriter) Unmark(id int64) error {
	if m.unmark != nil {
		m.unmark(id)
	}
	return m.Writer.Unmark(id)
}

// A change counts as begun only once its mark lies in backup.
func TestBackupMarkBeforeRunning(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Fog")
	if err := w.service(&markWriter{Writer: w.writer(), mark: testkit.ErrFail}).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
		t.Errorf("%v", err)
	}
	if state := w.state(t, planned.ID); state != model.StatePlanned {
		t.Errorf("state %s", state)
	}
}

// The mark goes only once its change is over.
func TestBackupMarkUntilEnd(t *testing.T) {
	w := newBackup(t)
	unmarked := 0
	writer := &markWriter{Writer: w.writer(), unmark: func(id int64) {
		unmarked++
		if state := w.state(t, id); state.Open() {
			t.Errorf("unmarked change %d: %s", id, state)
		}
	}}
	planned := w.retirement(t, "Fog")
	if err := w.service(writer).Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service(writer).Undo(planned.ID); err != nil {
		t.Fatal(err)
	}

	// One that is taken back ends too.
	failed := w.retirement(t, "Sea")
	if err := w.service(&failingOnce{Writer: writer, at: 0, then: writer}).Apply(failed.ID); !errors.Is(err, testkit.ErrFail) {
		t.Fatal(err)
	}
	if unmarked != 3 {
		t.Errorf("%d unmarked", unmarked)
	}
}

// The next change that retires leaves the mark of an open one.
func TestBackupMarkOfOpen(t *testing.T) {
	w := newBackup(t)
	id, free := w.stuck(t)
	if err := w.good().Apply(w.retirement(t, "Sea").ID); err != nil {
		t.Fatal(err)
	}
	free()
	if err := w.good().Retry(id); err != nil || w.state(t, id) != model.StateFailed {
		t.Errorf("%v, %s", err, w.state(t, id))
	}
}
