package history_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// deletion moves a folder of the inbox with two files to the trash.
func (w world) deletion(t *testing.T) model.Change {
	t.Helper()
	return w.deletionTo(t, "now-inbox/fog")
}

// deletionTo is one whose files get this folder of the trash.
func (w world) deletionTo(t *testing.T, folder string) model.Change {
	t.Helper()
	var held []plan.Held
	for _, name := range []string{"1.flac", "2.flac"} {
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "fog", name), nil)
		sum, err := scan.SumAt(w.folders, model.Place{Root: model.RootInbox, Rel: "fog/" + name})
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, plan.Held{Name: name, Sum: sum})
	}
	out, err := plan.Shelve("fog", held, model.Place{Root: model.RootTrash, Rel: folder})
	if err != nil {
		t.Fatal(err)
	}
	if out, err = w.changes.Preview(out, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	if err := w.changes.Apply(out.ID); err != nil {
		t.Fatal(err)
	}
	return out
}

// An undo of a deletion that broke off keeps the files of both in mind.
func TestTrashUndoCut(t *testing.T) {
	w := counting(t)
	c := w.deletion(t)

	broken := w.service(&testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: 0, How: testkit.FailCrashAfter})
	func() {
		defer func() { _ = recover() }()
		_, _ = broken.Undo(c.ID)
		t.Fatal("no crash")
	}()

	got := w.counted(t, func(history.TrashList) bool { return true })
	if len(got.Rows) != 1 || got.Rows[0].ID != c.ID || !got.Rows[0].Open() || got.Rows[0].Partial() || got.Rows[0].Action != history.ActionNone {
		t.Errorf("rows %+v", got.Rows)
	}
}

// An undo that came and went back while the disk was walked leaves the change
// to the next count.
func TestTrashUndoDuringCount(t *testing.T) {
	w := newWorld(t)
	w.history.UseCounts(jobs.New()) // never served
	c := w.deletion(t)
	moved := filepath.Join(w.folders[model.RootTrash], "now-inbox")
	if err := os.Rename(moved, moved+"-away"); err != nil {
		t.Fatal(err)
	}

	came := false
	during := cutAfter{t.Context(), func() bool {
		if came {
			return false
		}
		came = true
		if _, err := w.log.Add(model.Change{Kind: model.ChangeUndo, State: model.StateFailed, Undoes: c.ID, Folder: c.Folder, Created: time.Now()}); err != nil {
			t.Error(err)
		}
		return false
	}}
	if err := w.history.Count(during); err != nil {
		t.Fatal(err)
	}
	if got := w.trash(t, history.TrashFilter{}); len(got.Rows) != 1 || got.Rows[0].Counted != history.CountWaiting {
		t.Errorf("rows %+v", got.Rows)
	}
}
