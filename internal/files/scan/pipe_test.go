package scan_test

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// pipe makes a named pipe; who still waits to read it is let go at the end.
func pipe(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
	})
}

// Only an ordinary file is read as a cover: a pipe, also behind a link,
// would be waited for without end.
func TestSmallCoverPipe(t *testing.T) {
	folders := testkit.Folders(t)
	dir := folders[model.RootInbox]
	pipe(t, filepath.Join(dir, "cover.jpg"))
	if err := os.Symlink("cover.jpg", filepath.Join(dir, "front.jpg")); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"cover.jpg", "front.jpg"} {
		done := make(chan model.Cover, 1)
		go func() {
			cover, _ := scan.SmallCover(folders, model.Place{Root: model.RootInbox, Rel: name})
			done <- cover
		}()
		select {
		case cover := <-done:
			if cover.Thumb != nil {
				t.Errorf("%s: a picture", name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still waiting", name)
		}
	}
}

// What would be waited for is no file of the inbox; the library stays as it was.
func TestNamesPipe(t *testing.T) {
	folders := testkit.Folders(t)
	for root, want := range map[model.Root][]string{model.RootInbox: {"a.txt"}, model.RootLibrary: {"a.txt", "link", "pipe"}} {
		dir := filepath.Join(folders[root], "A")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		pipe(t, filepath.Join(dir, "pipe"))
		if err := os.Symlink("pipe", filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}

		got, err := scan.Names(folders, model.Place{Root: root, Rel: "A"})
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v, want %v", root, got, err, want)
		}
	}
}
