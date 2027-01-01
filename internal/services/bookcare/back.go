package bookcare

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/books"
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
	backLater FixWhy = "later" // Later took the files since
	backGone  FixWhy = "gone"  // Files are not where the change put them
	backNew   FixWhy = "new"   // Files came into the folder of the book since
	backSince FixWhy = "since" // Files are not as the change left them
	backFull  FixWhy = "old"   // Files lie in the folder it came from
	backWay   FixWhy = "over"  // Files, a link or a file where a folder above that would be
	backTrash FixWhy = "trash" // the old file is no longer in the trash
)

// Back lists the changes of a run that can be taken back, newest first. There
// are none while nothing may change or a run of the library goes on.
func (s *Care) Back(library string, run int64) ([]model.Change, error) {
	lib := s.tended[library]
	if run == 0 || !s.CanBack(library) {
		return nil, nil
	}
	return lib.Changes.OfRun(run)
}

// CanBack says whether a run of the library can be taken back now.
func (s *Care) CanBack(library string) bool {
	// A run over originals goes on in all libraries: its changes are not all yet.
	return s.tended[library] != nil && s.fixable(library) == nil && !s.retiringAll()
}

// Newer returns the change that had better go back before these of a library, or 0.
func (s *Care) Newer(library string, changes []model.Change) (int64, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return 0, err
	}
	return lib.Changes.Newer(changes)
}

// NoBack says why Back lists nothing.
func (s *Care) NoBack(library string) error {
	if _, err := s.shelf(library); err != nil {
		return err
	}
	if s.retiringAll() {
		return books.ErrNotNow // see CanBack
	}
	return cmp.Or(s.fixable(library), ErrNoneBack)
}

// AskBack queues taking back what still stands of a run.
func (s *Care) AskBack(library string, run int64) error {
	lib, err := s.shelf(library)
	if err != nil {
		return err
	}
	defer s.books.HoldTurn()()
	stand, err := s.Back(library, run)
	if err != nil {
		return err
	}
	if len(stand) == 0 {
		return s.NoBack(library)
	}
	kept := keptRun{Run: run}
	for _, made := range stand {
		kept.Back = append(kept.Back, keptBack{ID: made.ID, Folder: []byte(made.Folder)})
	}
	return s.start(lib, Fixing{Total: len(stand), Run: run, Back: true}, kept, s.tasksOf(lib, kept))
}

func (l *tended) backTasks(stand []model.Change) (tasks []task) {
	for _, made := range stand {
		tasks = append(tasks, task{pick: Pick{Folder: made.Folder}, change: made.ID, do: func(ctx context.Context) error { return l.takeBack(ctx, made.ID) }})
	}
	return tasks
}

// takeBack undoes one change.
func (l *tended) takeBack(ctx context.Context, id int64) error {
	err := l.Changes.UndoUnlessDone(id)
	if err == nil || change.Unwritable(err) {
		return err
	}
	made, get := l.Changes.Get(id)
	switch {
	case get != nil:
		return err
	case errors.Is(err, fs.ErrPermission):
		return l.shutOff(ctx, made, err)
	case errors.Is(err, change.ErrNoOriginal):
		return FixSkip{Why: backTrash}
	case errors.Is(err, change.ErrChanged), errors.Is(err, change.ErrOccupied), errors.Is(err, fs.ErrNotExist):
		return l.told(made, l.unlike(ctx, made))
	}
	return err
}

// told gives a later change as the reason if that took the files which are gone or
// altered now. The files have refused already: this only explains it.
//
// The audio tells: a cover or a name another book may have too. Only a book whose audio
// is all in place, and a text, are known without.
func (l *tended) told(made model.Change, why error) error {
	skip, ok := errors.AsType[FixSkip](why)
	if !ok || skip.Why != backGone && skip.Why != backSince {
		return why
	}
	files := slices.DeleteFunc(slices.Clone(skip.Files), func(name string) bool { return !scan.Music(name) })
	if len(files) == 0 && (skip.Why == backSince || !made.Moves()) {
		files = skip.Files
	}

	left, taken := leftBy(made), map[string]string{}
	for _, file := range files {
		taken[file] = left[file]
	}
	later, err := l.Changes.Took(made, taken)
	if err != nil {
		return errors.Join(why, err)
	}
	if later != 0 {
		return FixSkip{Why: backLater, Later: later}
	}
	return why
}

// leftBy are the files a change put into the library, with their sums.
func leftBy(made model.Change) map[string]string {
	left := map[string]string{}
	for _, step := range made.Steps {
		if step.To.Root == model.RootLibrary {
			left[step.To.Rel] = step.FromSum
		}
	}
	return left
}

// shutOff says why there is no right to take back a change. A file nobody may read is not
// known to be altered.
func (l *tended) shutOff(ctx context.Context, made model.Change, err error) error {
	if skip, ok := errors.AsType[FixSkip](l.unlike(ctx, made)); ok && skip.Why != backSince {
		return skip
	}
	return err
}

// unlike says what is not as a change left it: the change tells of one file only,
// the owner needs all, and first what he can put right.
func (l *tended) unlike(ctx context.Context, made model.Change) error {
	if !made.Moves() {
		if name, err := l.over(made.Folder); err != nil || name != "" {
			return cmp.Or(err, error(FixSkip{Why: backWay, Files: []string{name}}))
		}
	}
	left := leftBy(made)
	names, err := l.lies(ctx, made.Folder)
	if err != nil {
		return err
	}
	var gone, altered []string
	for _, name := range slices.Sorted(maps.Keys(left)) {
		if !slices.Contains(names, name) {
			gone = append(gone, name)
		} else if now, err := scan.SumAt(l.Folders, model.Place{Root: model.RootLibrary, Rel: name}); err != nil || now != left[name] {
			altered = append(altered, name)
		}
	}
	if gone != nil {
		return FixSkip{Why: backGone, Files: gone}
	}

	if !made.Moves() {
		return FixSkip{Why: backSince, Files: altered}
	}
	more := slices.DeleteFunc(names, func(name string) bool { return left[name] != "" })
	if len(more) > 0 {
		return inWay(backNew, more, made.Folder, left)
	}
	if altered != nil {
		return FixSkip{Why: backSince, Files: altered}
	}
	return l.noWay(ctx, made)
}

// noWay says what is on the way to the folder a book came from, or in it.
func (l *tended) noWay(ctx context.Context, made model.Change) error {
	if name, err := l.over(made.Replaces); err != nil {
		return err
	} else if name != "" && name != made.Replaces {
		return FixSkip{Why: backWay, Files: []string{name}}
	}

	old, err := l.lies(ctx, made.Replaces)
	old = slices.DeleteFunc(old, func(name string) bool { return model.LiesBelow(name, made.Folder) })
	if err != nil || len(old) == 0 {
		return cmp.Or(err, books.ErrChanged) // put right meanwhile
	}
	return inWay(backFull, old, made.Folder, nil)
}

// over names the file or link where a folder, or one above it, would be, or "".
func (l *tended) over(folder string) (string, error) {
	name, err := scan.Obstacle(l.Folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return "", FixSkip{Why: fixShut, Files: []string{name}}
	}
	return name, nil
}

// lies names all in a folder of the library: nothing if it is gone.
func (l *tended) lies(ctx context.Context, folder string) ([]string, error) {
	names, shut, err := scan.Outside(ctx, l.Folders, model.Place{Root: model.RootLibrary, Rel: folder}, func(string) bool { return false })
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if errors.Is(err, fs.ErrPermission) {
		// The folder itself, or one above it that lets nobody in.
		at, look := scan.Obstacle(l.Folders, model.Place{Root: model.RootLibrary, Rel: folder})
		if look == nil {
			at = folder
		}
		shut = []string{at}
	}
	if shut != nil {
		return nil, FixSkip{Why: fixShut, Files: shut}
	}
	return names, err
}

// inWay parts what is in the way of the book that lies in home: files, and other
// books, none of which is to be torn apart. The files tell what is a book, as the
// catalogue may be older than them. A folder with files of the book itself, which
// left has, is not named: they would go along.
func inWay(why FixWhy, names []string, home string, left map[string]string) FixSkip {
	out := FixSkip{Why: why}
	for _, name := range names {
		book := bookOf(name)
		if book == "" || book == home || slices.Contains(out.By, book) {
			continue
		}
		own := func(file string) bool { return model.LiesBelow(file, book) }
		if !slices.ContainsFunc(slices.Collect(maps.Keys(left)), own) {
			out.By = append(out.By, book)
		}
	}
	for _, name := range names {
		if !slices.ContainsFunc(out.By, func(book string) bool { return model.LiesBelow(name, book) }) {
			out.Files = append(out.Files, name)
		}
	}
	return out
}

// bookOf is the folder of the book a file is audio of: "Fog" for "Fog/CD1/1.mp3". ""
// for all else and what is hidden.
func bookOf(name string) string {
	folder := path.Dir(name)
	if !scan.Music(name) || books.Hidden(model.File{Name: name}) || strings.Contains("/"+folder, "/.") && folder != "." {
		return ""
	}
	if up := path.Dir(folder); up != "." && books.IsDisc(path.Base(folder)) {
		return up
	}
	return folder
}
