package change_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// A library is there with its mark, or, before it ever got one, with music or
// a trash. Asking makes no file.
func TestPresent(t *testing.T) {
	music := func(w world) string { return w.folders[model.RootLibrary] }
	mark := func(w world) string { return filepath.Join(music(w), scan.MarkName) }
	another := func(w world) error { return os.WriteFile(mark(w), []byte("another"), 0o644) }
	unreadable := func(w world) error { // a folder in its place, as root may read anything
		if err := os.RemoveAll(mark(w)); err != nil {
			return err
		}
		return os.Mkdir(mark(w), 0o755)
	}
	for name, c := range map[string]struct {
		marked, trash, audio bool
		change               func(w world) error
		want                 error
	}{
		"known":                {marked: true, trash: true},
		"known, no trash":      {marked: true},
		"known, another mark":  {marked: true, trash: true, audio: true, change: another, want: change.ErrLibrary},
		"known, unreadable":    {marked: true, trash: true, change: unreadable, want: syscall.EISDIR},
		"new, mark in folder":  {trash: true, change: another},
		"new, unreadable":      {audio: true, change: unreadable, want: syscall.EISDIR},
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
		marks := repos.NewMark(w.db).Of(w.of)
		stored, err := marks.Get()
		if err != nil {
			t.Fatal(err)
		}
		if err := w.good().Present(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if now, err := marks.Get(); err != nil || now != stored {
			t.Errorf("%s: the mark is %q, %v, was %q", name, now, err, stored)
		}
		if _, err := os.Stat(w.folders[model.RootTrash]); (err == nil) != c.trash {
			t.Errorf("%s: the trash was made or lost: %v", name, err)
		}
	}
}
