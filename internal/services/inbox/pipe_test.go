package inbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// inInbox is the path of a file of the inbox.
func (w *waitWorld) inInbox(rel string) string {
	return filepath.Join(w.folders[model.RootInbox], rel)
}

// listing names the files of the inbox and the trash.
func (w *waitWorld) listing(t *testing.T) (out string) {
	t.Helper()
	for _, root := range []model.Root{model.RootInbox, model.RootTrash} {
		must(t, filepath.WalkDir(w.folders[root], func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() != ".lock" {
				out += path + "\n"
			}
			return err
		}))
	}
	return out
}

// A folder with a pipe is neither moved nor thrown away: nothing of it goes.
func TestShelvePipe(t *testing.T) {
	for _, a := range []ask{{kind: askTrash}, {kind: askMove, wish: wish{Lane: "preview"}}} {
		w := newWait(t, "auto/A")
		must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
		testkit.Within(t, func() { w.pass(t, quietNow()) })
		testkit.Pipe(t, w.inInbox("auto/A/02.flac"))
		testkit.Pipe(t, w.inInbox("auto/A/zz.jpg"))
		before := w.listing(t)

		testkit.Within(t, func() { must(t, w.shelveLocked(context.Background(), w.row(t, "auto/A"), a)) })
		if got := w.listing(t); got != before {
			t.Errorf("%s: moved:\n%s", a.kind, got)
		}
		if row := (Result{Found: w.row(t, "auto/A")}); row.Odd() == "" {
			t.Errorf("%s: problem %q", a.kind, row.Problem)
		}
	}
}

// With a pipe in the place of an original in the trash the undo is refused
// before anything moves.
func TestUndoPipe(t *testing.T) {
	w := newWait(t)
	testkit.Album(t, w.folders, "auto/A", ".flac", 3)
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	testkit.Within(t, func() {
		w.pass(t, quietNow())
		must(t, w.shelveLocked(context.Background(), w.row(t, "auto/A"), ask{kind: askTrash}))
	})
	changes, err := w.changes.List(1)
	must(t, err)
	trashed, err := filepath.Glob(filepath.Join(w.folders[model.RootTrash], "*", "auto", "A", "track 2.flac"))
	must(t, err)
	if len(changes) != 1 || len(trashed) != 1 {
		t.Fatalf("not thrown away: %v, %v", changes, trashed)
	}
	must(t, os.Remove(trashed[0]))
	testkit.Pipe(t, trashed[0])
	before := w.listing(t)

	testkit.Within(t, func() {
		if _, err := w.changes.Undo(changes[0].ID); err == nil {
			t.Error("undone")
		}
	})
	if got := w.listing(t); got != before {
		t.Errorf("moved:\n%s", got)
	}
}
