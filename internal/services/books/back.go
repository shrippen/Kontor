package books

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"

	"kontor/internal/files/scan"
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
	backLater FixWhy = "later" // Later wrote the book since
	backGone  FixWhy = "gone"  // Files are not where the change put them
	backNew   FixWhy = "new"   // Files came into the folder of the book since
	backSince FixWhy = "since" // Files are not as the change left them
	backFull  FixWhy = "old"   // Files lie in the folder it came from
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
	return s.start(lib, Fixing{Total: len(stand), Run: run, Back: true}, lib.backTasks(stand))
}

func (l *shelf) backTasks(stand []model.Change) (tasks []task) {
	for _, made := range stand {
		tasks = append(tasks, task{pick: Pick{Folder: made.Folder}, change: made.ID, do: func(ctx context.Context) error { return l.takeBack(ctx, made.ID) }})
	}
	return tasks
}

// takeBack undoes one change. If the owner did it meanwhile, it is done.
func (l *shelf) takeBack(ctx context.Context, id int64) error {
	_, err := l.Changes.Undo(id)
	if err == nil || change.Unwritable(err) {
		return err
	}
	if later, ok := errors.AsType[*change.LaterError](err); ok {
		return FixSkip{Why: backLater, Later: later.ID}
	}
	made, get := l.Changes.Get(id)
	switch {
	case get != nil:
		return err
	case errors.Is(err, change.ErrState) && made.State == model.StateUndone:
		return nil
	case errors.Is(err, change.ErrNoOriginal):
		return FixSkip{Why: backTrash}
	case errors.Is(err, change.ErrChanged), errors.Is(err, change.ErrOccupied), errors.Is(err, fs.ErrNotExist):
		return l.unlike(ctx, made)
	}
	return err
}

// unlike says what is not as a change left it: the change tells of one file only,
// the owner needs all, and first what he can put right.
func (l *shelf) unlike(ctx context.Context, made model.Change) error {
	left := map[string]string{} // the files it made → hash
	for _, step := range made.Steps {
		if step.To.Root == model.RootLibrary {
			left[step.To.Rel] = step.FromSum
		}
	}
	names, err := l.lies(ctx, made.Folder)
	if err != nil {
		return err
	}
	var gone, other []string
	for _, name := range slices.Sorted(maps.Keys(left)) {
		if !slices.Contains(names, name) {
			gone = append(gone, name)
		} else if now, err := scan.SumAt(l.Folders, model.Place{Root: model.RootLibrary, Rel: name}); err != nil || now != left[name] {
			other = append(other, name)
		}
	}
	if gone != nil {
		return FixSkip{Why: backGone, Files: gone}
	}

	if !made.Moves() {
		return FixSkip{Why: backSince, Files: other}
	}
	more := slices.DeleteFunc(names, func(name string) bool { return left[name] != "" })
	if len(more) > 0 {
		return l.inWay(backNew, more, made.Folder)
	}
	if other != nil {
		return FixSkip{Why: backSince, Files: other}
	}
	old, err := l.lies(ctx, made.Replaces)
	old = slices.DeleteFunc(old, func(name string) bool { return inside(made.Folder, name) })
	if err != nil || len(old) == 0 {
		return cmp.Or(err, errChanged) // put right meanwhile
	}
	return l.inWay(backFull, old, made.Folder)
}

// lies names all in a folder of the library: nothing if it is gone.
func (l *shelf) lies(ctx context.Context, folder string) ([]string, error) {
	names, shut, err := scan.Outside(ctx, l.Folders, model.Place{Root: model.RootLibrary, Rel: folder}, func(string) bool { return false })
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && shut != nil {
		err = FixSkip{Why: fixShut, Files: shut}
	}
	return names, err
}

// inWay parts what is in the way of the book that lies in home: the files of no book
// the catalogue knows, and a book, which is not to be torn apart.
func (l *shelf) inWay(why FixWhy, names []string, home string) error {
	cards, err := l.Books.Cards()
	if err != nil {
		return err
	}
	books := map[string]bool{}
	for _, book := range cards {
		books[book.Folder] = book.Folder != home
	}
	out := FixSkip{Why: why}
	for _, name := range names {
		up := path.Dir(name)
		for _, known := books[up]; !known && up != "."; _, known = books[up] {
			up = path.Dir(up)
		}
		if books[up] {
			out.By = cmp.Or(out.By, up)
		} else {
			out.Files = append(out.Files, name)
		}
	}
	return out
}
