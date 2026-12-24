package books

import (
	"cmp"
	"context"
	"errors"
	"io/fs"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// A whole run is taken back as it was made, one change after the other:
//
//	history: changes of run 7 that stand ─► AskBack ─► one job, the newest first
//	                                                     per change: Undo
//
// Nothing but the history is needed, so it works after a restart too, and once
// more for what was left.

// ErrNoneBack means no change of the run stands any more.
var ErrNoneBack = errors.New("nothing of this run is left to take back")

const (
	backLater FixWhy = "later" // another change wrote the book since
	backSince FixWhy = "since" // the files are not as the change left them
	backFull  FixWhy = "old"   // files lie in the folder it came from
	backTrash FixWhy = "trash" // the old file is no longer in the trash
)

// Back lists the changes of a run that can be taken back, newest first. There
// are none while nothing may change or a run of the library goes on.
func (s *Service) Back(library string, run int64) ([]model.Change, error) {
	lib := s.shelves[library]
	if lib == nil || run == 0 || s.fixable(library) != nil {
		return nil, nil
	}
	return lib.Changes.OfRun(run)
}

// NoBack says why Back lists nothing.
func (s *Service) NoBack(library string) error {
	if _, err := s.shelf(library); err != nil {
		return err
	}
	return cmp.Or(s.fixable(library), ErrNoneBack)
}

// AskBack queues taking back what still stands of a run.
func (s *Service) AskBack(library string, run int64) error {
	lib, err := s.shelf(library)
	if err != nil {
		return err
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	stand, err := s.Back(library, run)
	if err != nil {
		return err
	}
	if len(stand) == 0 {
		return s.NoBack(library)
	}

	var tasks []task
	for _, made := range stand {
		tasks = append(tasks, task{folder: made.Folder, change: made.ID, do: func(context.Context) error { return lib.takeBack(made.ID) }})
	}
	return s.start(lib, Fixing{Total: len(tasks), Run: run, Back: true}, tasks)
}

// takeBack undoes one change. If the owner did it meanwhile, it is done.
func (l *shelf) takeBack(id int64) error {
	_, err := l.Changes.Undo(id)
	if errors.Is(err, change.ErrState) {
		if now, get := l.Changes.Get(id); get == nil && now.State == model.StateUndone {
			return nil
		}
	}
	for _, known := range []struct {
		err error
		why FixWhy
	}{
		{change.ErrLater, backLater}, {change.ErrNoOriginal, backTrash}, {change.ErrChanged, backSince},
		{fs.ErrNotExist, backSince}, {change.ErrOccupied, backFull},
	} {
		if errors.Is(err, known.err) && !change.Unwritable(err) {
			return FixSkip{Why: known.why}
		}
	}
	return err
}
