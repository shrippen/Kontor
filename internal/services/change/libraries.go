package change

import (
	"errors"
	"fmt"

	"kontor/internal/model"
)

// ErrNoLibrary means kontor.yaml no longer names the library of a change: it
// can be shown, but nobody knows its folders.
var ErrNoLibrary = errors.New("its library is not in kontor.yaml")

// Libraries are the services by the name of their library.
//
//	change 7, library "" ───────────► service of the music ─► its folders ─┐
//	change 8, library "audiobooks" ─► service of the books ─► its folders ─┴─ one inbox, one lock
type Libraries map[string]*Service

// Of returns the service that may carry out a change or take it back.
func (l Libraries) Of(change model.Change) (*Service, error) {
	service := l[change.Library]
	if service == nil {
		return nil, fmt.Errorf("change %d: %w: %q", change.ID, ErrNoLibrary, change.Library)
	}
	return service, nil
}

// Adopt makes the folder that is there now the known one of a library, see
// Service.Adopt. A folder that belongs to another of them, e.g. through a
// link, is refused: two services would work on the same files. One that is no
// longer among them, as after a new name in kontor.yaml, does not count.
func (l Libraries) Adopt(name string) error { return l[name].adopt(l) }

// free makes sure no library but the one of this name has the mark.
func (l Libraries) free(mark, name string) error {
	for other, service := range l {
		if other == name {
			continue
		}
		known, err := service.marks.Get()
		if err != nil {
			return err
		}
		if known != mark {
			continue
		}
		if other == model.MusicLibrary {
			return errors.New("this folder is that of the music")
		}
		return fmt.Errorf("this folder is that of the library %q", other)
	}
	return nil
}
