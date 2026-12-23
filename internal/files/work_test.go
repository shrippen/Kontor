package files_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// put writes a small file with its folders.
func put(t *testing.T, path string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte("x"), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// Of the work folder only whole books someone needs stay; what Kontor did not
// make, and what a link leads to, is never touched.
func TestTidyWork(t *testing.T) {
	base := t.TempDir()
	work, outside := filepath.Join(base, "work"), filepath.Join(base, "outside")
	folders := files.Folders{model.RootWork: work}
	none := func(string) bool { return false }
	if err := folders.TidyWork(none); err != nil {
		t.Errorf("without the folder: %v", err)
	}

	name := func(digit string) string { return strings.Repeat(digit, 32) }
	needed, orphan, half := name("a"), name("b"), name("c")
	for _, file := range []string{needed + "/book.m4b", needed + "/.join-1/joined.aac", orphan + "/book.m4b", half + "/.join-2/book.m4b", "7/book.m4b", "notes.txt"} {
		put(t, filepath.Join(work, file))
	}
	put(t, filepath.Join(outside, "book.m4b"))
	if err := os.Symlink(outside, filepath.Join(work, name("d"))); err != nil {
		t.Fatal(err)
	}

	if err := folders.TidyWork(func(name string) bool { return name == needed || name == half }); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := filepath.WalkDir(work, func(path string, _ fs.DirEntry, err error) error {
		got = append(got, strings.TrimPrefix(path, work))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "/7", "/7/book.m4b", "/" + needed, "/" + needed + "/book.m4b", "/" + name("d"), "/notes.txt"}
	if !slices.Equal(got, want) {
		t.Errorf("left %q", got)
	}
	if _, err := os.Stat(filepath.Join(outside, "book.m4b")); err != nil {
		t.Error(err)
	}
}

// A folder is made empty, and never outside the work folder.
func TestNewWork(t *testing.T) {
	work := filepath.Join(t.TempDir(), "config", "work")
	folders := files.Folders{model.RootWork: work}
	name := strings.Repeat("a", 32)
	put(t, filepath.Join(work, name, ".join-1/x"))
	if err := folders.NewWork(name); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(filepath.Join(work, name)); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
	for _, bad := range []string{"", ".", "..", "../x", "7", name + "/x"} {
		if err := folders.NewWork(bad); !errors.Is(err, files.ErrOutside) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := (files.Folders{}).NewWork(name); !errors.Is(err, files.ErrOutside) {
		t.Errorf("no work folder: %v", err)
	}
}
