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
