package change_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// losing has something happen to the disk once the step into last is done and
// hashed.
type losing struct {
	*apply.Writer
	last model.Place
	lose func() error
	done bool
}

func (l *losing) Do(step model.Step) error {
	l.done = step.To == l.last
	return l.Writer.Do(step)
}

func (l *losing) Sum(place model.Place) (string, error) {
	sum, err := l.Writer.Sum(place)
	if !l.done {
		return sum, err
	}
	l.done = false
	return sum, errors.Join(err, l.lose())
}

// What cannot be read after a change stays in the catalogue as it was: the
// next scan tells.
func TestUnreadAlbumStays(t *testing.T) {
	for name, lose := range map[string]func(library string) error{
		"a link out of the library takes the place of the folder": func(library string) error {
			dir := filepath.Join(library, editFolder)
			return errors.Join(os.Rename(dir, dir+".away"), os.Symlink(os.TempDir(), dir))
		},
		// As when its disk is not mounted any more: the folder is not there.
		"the library goes": func(library string) error { return os.Rename(library, library+".away") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			planned := w.edited(t, ".flac")
			writer := &losing{Writer: apply.New(w.folders, apply.Writable), last: planned.Steps[len(planned.Steps)-1].To,
				lose: func() error { return lose(w.folders[model.RootLibrary]) }}

			err := w.service(writer).Apply(planned.ID)
			if err == nil || !strings.Contains(err.Error(), editFolder) {
				t.Errorf("no word of the unread folder: %v", err)
			}
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("state %s", state)
			}
			if _, err := repos.NewAlbums(w.db).Get(editFolder); err != nil {
				t.Errorf("out of the catalogue: %v", err)
			}
		})
	}
}
