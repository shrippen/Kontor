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
		if err == nil || !strings.HasSuffix(err.Error(), "make the empty file "+mark) {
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
