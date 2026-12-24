package scan

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// stat fails for a file whose name is known, as in a folder without the right to
// enter it.
type stat struct {
	fs.DirEntry
	err error
}

func (s stat) Info() (fs.FileInfo, error) { return nil, s.err }

// failing is filepath.WalkDir on a disk where one place cannot be read.
func failing(at string, how error) walker {
	return func(root string, fn fs.WalkDirFunc) error {
		return filepath.WalkDir(root, func(abs string, entry fs.DirEntry, err error) error {
			rel, _ := filepath.Rel(root, abs)
			if rel != at {
				return fn(abs, entry, err)
			}
			broken := &fs.PathError{Op: "open", Path: abs, Err: how}
			if !entry.IsDir() {
				return fn(abs, stat{entry, broken}, nil)
			}
			if err := fn(abs, entry, nil); err != nil { // first the folder, then that it cannot be read
				return err
			}
			return fn(abs, entry, broken)
		})
	}
}

// Without the right to it one folder is left out and named; whatever else fails may
// be the whole disk, and ends the list.
func TestListShut(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"Ann/Fog/1.mp3", "Ann/Fog/CD2/2.mp3", "Ann/Fog/z.mp3", "Ann/Sea/3.mp3", "Bob/4.mp3", "5.mp3"} {
		if err := errors.Join(os.MkdirAll(filepath.Dir(filepath.Join(base, name)), 0o755), os.WriteFile(filepath.Join(base, name), nil, 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		at     string
		how    error
		shut   []string // nil: an error
		albums []string
	}{
		"a folder":            {"Ann/Fog", syscall.EACCES, []string{"Ann/Fog"}, []string{".", "Ann/Sea", "Bob"}},
		"a folder with more":  {"Ann", syscall.EPERM, []string{"Ann"}, []string{".", "Bob"}},
		"a file in it":        {"Ann/Fog/1.mp3", syscall.EACCES, []string{"Ann/Fog"}, []string{".", "Ann/Sea", "Bob"}},
		"its last file":       {"Ann/Fog/z.mp3", syscall.EACCES, []string{"Ann/Fog"}, []string{".", "Ann/Sea", "Bob"}},
		"a file in its disc":  {"Ann/Fog/CD2/2.mp3", syscall.EACCES, []string{"Ann/Fog/CD2"}, []string{".", "Ann/Fog", "Ann/Sea", "Bob"}},
		"the root":            {".", syscall.EACCES, nil, nil},
		"a file in the root":  {"5.mp3", syscall.EACCES, nil, nil},
		"an error of a disk":  {"Ann/Fog", syscall.EIO, nil, nil},
		"a share that is off": {"Ann/Fog", syscall.ESTALE, nil, nil},
		"a file on such":      {"Ann/Fog/1.mp3", syscall.EIO, nil, nil},
		"a folder that went":  {"Ann/Fog", syscall.ENOENT, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			albums, bare, err := list(t.Context(), files.Folders{model.RootLibrary: base}, model.RootLibrary, failing(c.at, c.how))
			shut, ok := errors.AsType[*ShutError](err)
			if ok != (c.shut != nil) || !ok && (!errors.Is(err, c.how) || albums != nil) {
				t.Fatalf("%v, %v", albums, err)
			}
			if !ok {
				return
			}
			if got := slices.Sorted(maps.Keys(albums)); !slices.Equal(got, c.albums) || !slices.Equal(shut.Folders, c.shut) {
				t.Errorf("%q, shut %q", got, shut.Folders)
			}
			if held, known := bare[c.shut[0]]; !known || held != nil {
				t.Errorf("bare %v", bare)
			}
			if held, known := bare["Ann/Fog/CD2"]; known && held != nil {
				t.Error("a folder in it passes for empty")
			}
		})
	}
}
