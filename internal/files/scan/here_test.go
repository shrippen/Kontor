package scan

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
)

// leaving is an entry whose file goes right after its size was read.
type leaving struct {
	fs.DirEntry
	path string
}

func (l leaving) Info() (fs.FileInfo, error) {
	info, err := l.DirEntry.Info()
	return info, errors.Join(err, os.Remove(l.path))
}

// Only a folder that is not there itself is gone. Goes a file while Here reads,
// the album is there all the same, and what was read of it is only half.
func TestHereWhileItChanges(t *testing.T) {
	const name = "a.flac"
	for when, change := range map[string]func(dir string, entries []fs.DirEntry) error{
		"a file goes, its name read": func(dir string, _ []fs.DirEntry) error {
			return os.Remove(filepath.Join(dir, name))
		},
		"a file goes, its size read": func(dir string, entries []fs.DirEntry) error {
			entries[0] = leaving{entries[0], filepath.Join(dir, name)}
			return nil
		},
		"the folder goes, its names read": func(dir string, _ []fs.DirEntry) error {
			return os.RemoveAll(dir)
		},
	} {
		dir := filepath.Join(t.TempDir(), "New")
		if err := errors.Join(os.Mkdir(dir, 0o755), os.WriteFile(filepath.Join(dir, name), nil, 0o644),
			os.WriteFile(filepath.Join(dir, "b.txt"), nil, 0o644)); err != nil {
			t.Fatal(err)
		}
		found, err := here(dir, model.Place{Root: model.RootLibrary, Rel: "New"}, func(dir string) ([]fs.DirEntry, error) {
			entries, err := os.ReadDir(dir)
			return entries, errors.Join(err, change(dir, entries))
		})
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %d tracks, %v; want an error that is not \"not there\"", when, len(found.Tracks), err)
		}
	}

	_, err := here(filepath.Join(t.TempDir(), "none"), model.Place{Root: model.RootLibrary, Rel: "none"}, os.ReadDir)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("none there: %v", err)
	}
}
