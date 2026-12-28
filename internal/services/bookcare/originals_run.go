package bookcare

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Many originals go to the trash in one run, as books are put right (fix.go):
//
//	page: ticks ─► Retirables: the preview ─► AskRetireAll ─► one job
//	         per original: all read? still as shown? ─► books.RetireShown
//
// Each is a change in the library of its book. All have the number of the run,
// by which AskRetireBack takes them back, in all libraries, after a restart too.

// askRetireAll is the job of a run over originals, and of taking one back.
const askRetireAll jobs.Kind = "originals.retire-all"

// Why an original did not come back.
const (
	refusedTrash    books.RefuseWhy = "trash"    // it is not in the trash any more
	refusedOccupied books.RefuseWhy = "occupied" // something is where it was
)

// AskRetireAll queues moving the picked originals to the trash.
func (s *Care) AskRetireAll(picks []books.OriginalPick) error {
	defer s.books.HoldTurn()()
	if err := s.mayRun(); err != nil {
		return err
	}
	if len(picks) == 0 {
		return ErrNonePicked
	}
	run, err := s.originalsNumber()
	if err != nil {
		return err
	}

	picks = books.Once(picks)
	now, tasks, kept := Fixing{Total: len(picks), Run: run}, []task{}, keptOriginals{Run: run}
	for _, pick := range picks {
		kept.Picks = append(kept.Picks, keptOriginal{Name: []byte(pick.Name), Library: pick.Book.Library, Folder: []byte(pick.Book.Folder), Seen: pick.Seen})
		lib := s.tended[pick.Book.Library]
		if lib == nil {
			now.skip(Pick{Folder: pick.Name}, FixSkip{Why: FixWhy(books.RefusedGone)})
			continue
		}
		do := func(ctx context.Context) error { return s.retireShown(ctx, pick, run) }
		tasks = append(tasks, task{lib: lib, pick: Pick{Folder: pick.Name}, do: do})
	}
	s.books.ClearRefused()
	return s.startRetiring(now, tasks, kept)
}

// mayRun says why no run over originals may be asked for now, or nil.
func (s *Care) mayRun() error {
	switch {
	case !s.books.HasOriginals():
		return books.ErrNoBackup
	case !s.serving():
		return books.ErrReadOnly
	case s.retiringAll():
		return books.ErrNotNow // pressed twice, or in another window
	}
	return nil
}

// fixNumber numbers a run of books of one library: above all that is stored in
// any, as a run over originals may be in others only, and above every one of
// those that waits.
func (s *Care) fixNumber() (int64, error) {
	run, err := s.nextRun()
	if err != nil {
		return 0, err
	}
	run = max(run, s.givenOriginals+1)
	s.given = max(s.given, run)
	return run, nil
}

// originalsNumber numbers a run over originals. It is in several libraries,
// where each counts its own runs: the time is above all of those, so that no
// run of one library has the number too.
func (s *Care) originalsNumber() (int64, error) {
	next, err := s.nextRun()
	if err != nil {
		return 0, err
	}
	run := max(time.Now().Unix(), s.given+1, next)
	s.given, s.givenOriginals = run, run
	return run, nil
}

// nextRun is a number no library has stored as a run.
func (s *Care) nextRun() (run int64, err error) {
	for _, name := range s.books.Names() {
		next, err := s.tended[name].Changes.NextRun()
		if err != nil {
			return 0, err
		}
		run = max(run, next)
	}
	return run, nil
}

func (s *Care) startRetiring(now Fixing, tasks []task, kept keptOriginals) error {
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	job := jobs.Job{Kind: askRetireAll, Data: data, Run: s.retiringRun(tasks)}
	before := s.originals.next(now) // before the job may count
	fixes, _ := s.books.Queues()
	if err := fixes.Add(job); err != nil {
		s.originals.set(before)
		return err
	}
	return nil
}

// retiringRun is the job of a run over originals. Cut short by the end of the
// program it says so, and is kept.
func (s *Care) retiringRun(tasks []task) func(context.Context) error {
	return func(ctx context.Context) error {
		s.originals.all(ctx, func(one task) *tended { return one.lib }, tasks)
		s.books.Warm()
		return ctx.Err()
	}
}

// retireShown is books.Service.RetireShown as a task of a run: an original that
// stays is one left out.
func (s *Care) retireShown(ctx context.Context, pick books.OriginalPick, run int64) error {
	kept, err := s.books.RetireShown(ctx, pick, run)
	if kept != nil {
		return FixSkip{Why: FixWhy(kept.Why), Err: kept.Err}
	}
	return err
}

// StopRetiring ends the run over originals after the one it is at.
func (s *Care) StopRetiring() {
	if fixes, _ := s.books.Queues(); fixes != nil {
		fixes.Stop(askRetireAll, "")
	}
}

func (s *Care) retiringAll() bool {
	fixes, _ := s.books.Queues()
	return fixes != nil && fixes.Busy(askRetireAll, "")
}

// Retiring says how far the last run over originals is; Folder of a skipped one
// is its name. It is gone after a restart.
func (s *Care) Retiring() Fixing {
	running := s.retiringAll() // first: a run that ends now has counted all

	s.originals.mu.Lock()
	defer s.originals.mu.Unlock()
	out := s.originals.now
	out.Running, out.Skipped = running, slices.Clone(out.Skipped)
	if fixes, _ := s.books.Queues(); fixes != nil {
		out.GaveUp = books.GivenUp(fixes, askRetireAll, "") != nil
	}
	return out
}

// RetiredIn lists the originals of a run that are still in the trash, newest
// first, of all libraries.
func (s *Care) RetiredIn(run int64) ([]model.Change, error) {
	var out []model.Change
	if run == 0 {
		return nil, nil
	}
	for _, name := range s.books.Names() {
		if s.tended[name].Changes == nil {
			continue
		}
		stand, err := s.tended[name].Changes.OfRun(run)
		if err != nil {
			return nil, err
		}
		out = append(out, slices.DeleteFunc(stand, func(c model.Change) bool { return !ofBackup(c) })...)
	}
	slices.SortFunc(out, func(a, b model.Change) int { return cmp.Compare(b.ID, a.ID) })
	return out, nil
}

// ofBackup says whether a change listed without its steps retired an original,
// see model.Change.Retires.
func ofBackup(c model.Change) bool {
	return strings.HasPrefix(c.Folder, model.Place{Root: model.RootBackup}.String())
}

// AskRetireBack queues bringing back what still can come back of a run.
func (s *Care) AskRetireBack(run int64) error {
	defer s.books.HoldTurn()()
	if err := s.mayRun(); err != nil {
		return err
	}
	stand, err := s.RetiredIn(run)
	if err != nil {
		return err
	}
	if len(stand) == 0 {
		return ErrNoneBack
	}

	var tasks []task
	kept := keptOriginals{Run: run}
	for _, made := range stand {
		kept.Back = append(kept.Back, keptBack{ID: made.ID, Folder: []byte(made.Title), Library: made.Library})
		lib := s.tended[made.Library]
		do := func(context.Context) error { return lib.bringBack(made.ID) }
		tasks = append(tasks, task{lib: lib, pick: Pick{Folder: made.Title}, change: made.ID, do: do})
	}
	return s.startRetiring(Fixing{Total: len(stand), Run: run, Back: true}, tasks, kept)
}

// bringBack undoes one change that retired. If the owner did it meanwhile, it
// is done.
func (l *tended) bringBack(id int64) error {
	_, err := l.Changes.Undo(id)
	if err == nil || change.Unwritable(err) {
		return err
	}
	made, get := l.Changes.Get(id)
	switch {
	case get != nil:
		return err
	case errors.Is(err, change.ErrState) && made.State == model.StateUndone:
		return nil
	case books.DiskFull(err):
		return books.EndsRun{Err: err}
	case errors.Is(err, change.ErrNoOriginal):
		return FixSkip{Why: FixWhy(refusedTrash)}
	case errors.Is(err, change.ErrOccupied), errors.Is(err, change.ErrBlocked):
		return FixSkip{Why: FixWhy(refusedOccupied)}
	}
	return FixSkip{Why: FixWhy(books.RefusedOther), Err: err.Error()}
}
