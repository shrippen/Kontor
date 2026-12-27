package history_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
)

// cutAfter ends once ok holds.
type cutAfter struct {
	context.Context
	ok func() bool
}

func (c cutAfter) Err() error {
	if c.ok() {
		return context.Canceled
	}
	return nil
}

// A count cut short keeps the libraries it has looked at.
func TestTrashPerLibrary(t *testing.T) {
	w := newWorld(t)
	base := t.TempDir()
	folders := files.Folders{model.RootInbox: w.folders[model.RootInbox], model.RootLibrary: filepath.Join(base, "books"), model.RootTrash: filepath.Join(base, "trash")}
	for _, dir := range []string{folders[model.RootLibrary], folders[model.RootTrash]} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	books := change.New(w.log.Of("books"), repos.NewMark(w.db).Of("books"), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{"books": books}).Adopt("books"); err != nil {
		t.Fatal(err)
	}
	w.history = history.New(change.Libraries{model.MusicLibrary: w.changes, "books": books}, w.log, w.queue)
	w.history.UseCounts(jobs.New()) // never served
	put(t, w.folders[model.RootTrash], "stray", "12345")
	put(t, folders[model.RootTrash], "stray", "123")

	counted := func() bool { return w.trash(t, history.TrashFilter{}).Bins[0].Loose.Files > 0 }
	if err := w.history.Count(cutAfter{t.Context(), counted}); err == nil {
		t.Fatal("not cut short")
	}
	if !counted() {
		t.Error("the music is not kept")
	}
}
