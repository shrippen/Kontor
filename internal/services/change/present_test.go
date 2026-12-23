package change_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// A library is there with its mark, or, before it ever got one, with music or
// a trash. Asking makes no file.
func TestPresent(t *testing.T) {
	music := func(w world) string { return w.folders[model.RootLibrary] }
	for name, c := range map[string]struct {
		marked, trash, audio bool
		change               func(w world) error
		want                 error
	}{
		"known":                {marked: true, trash: true},
		"known, no trash":      {marked: true},
		"known, mark gone":     {marked: true, trash: true, audio: true, change: func(w world) error { return os.Remove(filepath.Join(music(w), scan.MarkName)) }, want: change.ErrLibrary},
		"known, folder gone":   {marked: true, trash: true, change: func(w world) error { return os.RemoveAll(music(w)) }, want: change.ErrLibrary},
		"new, with music":      {audio: true},
		"new, empty":           {want: change.ErrNewLibrary},
		"new, empty and trash": {trash: true},
		"new, folder gone":     {trash: true, change: func(w world) error { return os.RemoveAll(music(w)) }, want: os.ErrNotExist},
	} {
		w := newWorld(t)
		if !c.marked { // newWorld adopts
			w.db = testkit.Database(t)
			if err := os.Remove(filepath.Join(music(w), scan.MarkName)); err != nil {
				t.Fatal(err)
			}
		}
		if c.audio {
			testkit.Audio(t, filepath.Join(music(w), "Ann/1.flac"), nil)
		}
		if !c.trash {
			if err := os.RemoveAll(w.folders[model.RootTrash]); err != nil {
				t.Fatal(err)
			}
		}
		if c.change == nil {
			c.change = func(world) error { return nil }
		}
		if err := c.change(w); err != nil {
			t.Fatal(err)
		}
		if err := w.good().Present(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if _, err := os.Stat(w.folders[model.RootTrash]); (err == nil) != c.trash {
			t.Errorf("%s: the trash was made or lost: %v", name, err)
		}
	}
}
