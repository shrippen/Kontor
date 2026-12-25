package change_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// blocking makes a folder unreadable once the step into last is done and
// hashed: a link out of the library takes its place.
type blocking struct {
	*apply.Writer
	last model.Place
	dir  string
	done bool
}

func (b *blocking) Do(step model.Step) error {
	b.done = step.To == b.last
	return b.Writer.Do(step)
}

func (b *blocking) Sum(place model.Place) (string, error) {
	sum, err := b.Writer.Sum(place)
	if !b.done {
		return sum, err
	}
	b.done = false
	return sum, errors.Join(err, os.Rename(b.dir, b.dir+".away"), os.Symlink(os.TempDir(), b.dir))
}

// What cannot be read after a change stays in the catalogue as it was: the
// next scan tells.
func TestUnreadAlbumStays(t *testing.T) {
	w := newWorld(t)
	planned := w.edited(t, ".flac")
	writer := &blocking{Writer: apply.New(w.folders, apply.Writable), last: planned.Steps[len(planned.Steps)-1].To,
		dir: filepath.Join(w.folders[model.RootLibrary], editFolder)}

	if err := w.service(writer).Apply(planned.ID); err == nil {
		t.Error("no word of the unread folder")
	}
	if state := w.state(t, planned.ID); state != model.StateApplied {
		t.Errorf("state %s", state)
	}
	if _, err := repos.NewAlbums(w.db).Get(editFolder); err != nil {
		t.Errorf("out of the catalogue: %v", err)
	}
}
