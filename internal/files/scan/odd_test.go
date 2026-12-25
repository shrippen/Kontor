package scan_test

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Nothing that reads a file waits for a pipe, also behind a link.
func TestReadPipe(t *testing.T) {
	folders := testkit.Folders(t)
	dir := folders[model.RootInbox]
	testkit.Pipe(t, filepath.Join(dir, "A", "cover.jpg"))
	testkit.Pipe(t, filepath.Join(dir, "A", "02.flac"))
	testkit.Pipe(t, filepath.Join(dir, "A", "info.txt"))
	if err := os.Symlink("cover.jpg", filepath.Join(dir, "A", "front.jpg")); err != nil {
		t.Fatal(err)
	}
	at := func(name string) model.Place { return model.Place{Root: model.RootInbox, Rel: "A/" + name} }

	for _, name := range []string{"cover.jpg", "front.jpg"} {
		testkit.Within(t, func() {
			if ok, err := scan.Readable(folders, at(name)); ok || err != nil {
				t.Errorf("readable %s: %v, %v", name, ok, err)
			}
			if _, err := scan.SumAt(folders, at(name)); err == nil {
				t.Errorf("sum of %s", name)
			}
			if _, err := scan.Cover(folders, at(name)); err == nil {
				t.Errorf("cover %s", name)
			}
		})
	}
	testkit.Within(t, func() {
		if _, _, err := scan.Text(folders, at("info.txt")); err == nil {
			t.Error("text of a pipe")
		}
		found, err := scan.Read(folders, model.Place{Root: model.RootInbox, Rel: "A"}, []model.File{{Name: "02.flac"}})
		if err != nil || len(found.Tracks) != 1 || found.Tracks[0].Problem == "" {
			t.Errorf("read: %+v, %v", found.Tracks, err)
		}
		if _, err := scan.Folder(folders, model.Place{Root: model.RootInbox, Rel: "A"}); err == nil {
			t.Error("a folder with pipes read")
		}
		if _, err := scan.Damaged(t.Context(), folders, model.Place{Root: model.RootInbox, Rel: "A"}); err == nil {
			t.Error("a pipe checked")
		}
	})
}
