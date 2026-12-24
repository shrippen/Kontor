package scan

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// vanishing removes a folder once its name was read from the one above, as
// another program may: the walk then finds it gone.
func vanishing(name string) walker {
	return func(root string, fn fs.WalkDirFunc) error {
		gone := filepath.Join(root, name)
		return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if path == gone && err == nil {
				err = os.RemoveAll(gone)
			}
			return fn(path, entry, err)
		})
	}
}

// Only a folder that is not there itself is free. Goes one below it while Kontor
// looks, somebody is at work there, and what comes after it was not seen.
func TestTakenWhileItChanges(t *testing.T) {
	for name, c := range map[string]struct {
		gone, file string
		want       bool
	}{
		"nothing goes, no file": {"", "", false},
		"before a file":         {"a.part", "z.flac", true},
		"below, before a file":  {"b/a.part", "z.flac", true},
		"no file is left":       {"a.part", "", true},
		"the folder itself":     {".", "", false},
	} {
		dir := filepath.Join(t.TempDir(), "New")
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, "a.part"), 0o755), os.MkdirAll(filepath.Join(dir, "b/a.part"), 0o755)); err != nil {
			t.Fatal(err)
		}
		if c.file != "" {
			if err := os.WriteFile(filepath.Join(dir, c.file), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		walk := walker(filepath.WalkDir)
		if c.gone != "" {
			walk = vanishing(c.gone)
		}
		if got, err := taken(dir, walk); err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}

	free, err := Taken(files.Folders{model.RootLibrary: t.TempDir()}, model.Place{Root: model.RootLibrary, Rel: "Ann/Fog"})
	if free || err != nil {
		t.Errorf("none there: %v %v", free, err)
	}
}

// Who asks for every file takes "not there" for "nothing in it": that is so of
// the folder itself alone.
func TestEveryWhileItChanges(t *testing.T) {
	for gone, itself := range map[string]bool{".": true, "a.part": false, "b/a.part": false} {
		dir := filepath.Join(t.TempDir(), "New")
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, "a.part"), 0o755), os.MkdirAll(filepath.Join(dir, "b/a.part"), 0o755), os.WriteFile(filepath.Join(dir, "z.flac"), nil, 0o644)); err != nil {
			t.Fatal(err)
		}
		if names, err := every(dir, vanishing(gone)); err == nil || errors.Is(err, fs.ErrNotExist) != itself {
			t.Errorf("%s gone: %q %v", gone, names, err)
		}
	}
}
