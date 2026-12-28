package books

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Many originals go to the trash in one run, as books are put right (fix.go):
//
//	page: ticks ─► Retirables: the preview ─► AskRetireAll ─► one job
//	         per original: all read? still as shown? ─► retire (originals_retire.go)
//
// Each is a change in the library of its book. All have the number of the run,
// by which AskRetireBack takes them back, in all libraries, after a restart too.

// askRetireAll is the job of a run over originals, and of taking one back.
const askRetireAll jobs.Kind = "originals.retire-all"

// Why an original did not come back.
const (
	refusedTrash    RefuseWhy = "trash"    // it is not in the trash any more
	refusedOccupied RefuseWhy = "occupied" // something is where it was
)

// OriginalPick is an original the owner picked, with what the page showed of
// it: its files and the book it became.
type OriginalPick struct {
	Name string
	Book BookAt
	Seen string
}

// Retirables parts the picked originals into those that may go now as shown and
// the others, going by the database. Each name counts once.
func (s *Service) Retirables(picks []OriginalPick) (can []Match, left []Refusal, err error) {
	if s.backup == nil {
		return nil, nil, ErrNoBackup
	}
	matches, err := s.matched()
	if err != nil {
		return nil, nil, err
	}
	known := map[string]Match{}
	for _, one := range matches {
		known[one.Name] = one
	}

	for _, pick := range once(picks) {
		match, there := known[pick.Name]
		if err := mayGoAs(match, there, pick); err != nil {
			left = append(left, *refusalOf(pick.Name, err))
			continue
		}
		can = append(can, match)
	}
	return can, left, nil
}

// once is the picks by name, each name once.
func once(picks []OriginalPick) []OriginalPick {
	out := slices.SortedStableFunc(slices.Values(picks), func(a, b OriginalPick) int { return strings.Compare(a.Name, b.Name) })
	return slices.CompactFunc(out, func(a, b OriginalPick) bool { return a.Name == b.Name })
}

// mayGoAs says why an original is not to go as it was shown, or nil.
func mayGoAs(match Match, there bool, pick OriginalPick) error {
	switch {
	case !there:
		return ErrNoOriginal
	case !match.MayGo() && (match.Why == WhyLibraries || match.Why == WhyBackup):
		return errBusy // something is being read
	case !match.MayGo():
		return ErrNotReady
	case match.Books[0] != pick.Book, match.Seen != pick.Seen:
		return errDiffers
	}
	return nil
}

// AskRetireAll queues moving the picked originals to the trash.
func (s *Care) AskRetireAll(picks []OriginalPick) error {
	defer s.books.holdTurn()()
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

	picks = once(picks)
	now, tasks, kept := Fixing{Total: len(picks), Run: run}, []task{}, keptOriginals{Run: run}
	for _, pick := range picks {
		kept.Picks = append(kept.Picks, keptOriginal{Name: []byte(pick.Name), Library: pick.Book.Library, Folder: []byte(pick.Book.Folder), Seen: pick.Seen})
		lib := s.tended[pick.Book.Library]
		if lib == nil {
			now.skip(Pick{Folder: pick.Name}, FixSkip{Why: FixWhy(refusedGone)})
			continue
		}
		do := func(ctx context.Context) error { return s.books.retireShown(ctx, pick, run) }
		tasks = append(tasks, task{lib: lib, pick: Pick{Folder: pick.Name}, do: do})
	}
	s.books.backup.refused.Store(nil)
	return s.startRetiring(now, tasks, kept)
}

// mayRun says why no run over originals may be asked for now, or nil.
func (s *Care) mayRun() error {
	switch {
	case s.books.backup == nil:
		return ErrNoBackup
	case !s.serving():
		return ErrReadOnly
	case s.retiringAll():
		return ErrNotNow // pressed twice, or in another window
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
	fixes, _ := s.books.queues()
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
		s.books.warm()
		return ctx.Err()
	}
}

// retireShown moves one original of a run, if it is still as the preview showed
// it. It waits for what is being read, as the run goes on for long.
func (s *Service) retireShown(ctx context.Context, pick OriginalPick, run int64) error {
	for {
		if _, err := s.awaitRead(ctx); err != nil {
			return cmp.Or(ctx.Err(), error(halt{err}))
		}
		// Stop waits for this one: it is not left half read.
		err := s.mayGoNow(pick)
		if err == nil {
			err = s.retire(context.WithoutCancel(ctx), pick.Name, pick.Book, run)
		}
		// A scan began since: again once it is over.
		if errors.Is(err, errBusy) && ctx.Err() == nil {
			continue
		}
		return s.judged(pick, err)
	}
}

// mayGoNow is mayGoAs of one picked original, by the database.
func (s *Service) mayGoNow(pick OriginalPick) error {
	matches, err := s.matched()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(matches, func(m Match) bool { return m.Name == pick.Name })
	if i < 0 {
		return ErrNoOriginal
	}
	return mayGoAs(matches[i], true, pick)
}

// judged tells what ends the run from what is of one original alone: a disk
// that is gone or full fails for all.
func (s *Service) judged(pick OriginalPick, err error) error {
	if _, ends := errors.AsType[halt](err); err == nil || ends || change.Unwritable(err) {
		return err
	}
	gone := cmp.Or(mounted(s.backup.folders, model.RootBackup), mounted(s.shelves[pick.Book.Library].Folders, model.RootLibrary))
	if gone != nil {
		return halt{gone}
	}
	if diskFull(err) {
		return halt{err}
	}
	why := refusalOf(pick.Name, err)
	return FixSkip{Why: FixWhy(why.Why), Err: why.Err}
}

// StopRetiring ends the run over originals after the one it is at.
func (s *Care) StopRetiring() {
	if fixes, _ := s.books.queues(); fixes != nil {
		fixes.Stop(askRetireAll, "")
	}
}

func (s *Care) retiringAll() bool {
	fixes, _ := s.books.queues()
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
	if fixes, _ := s.books.queues(); fixes != nil {
		out.GaveUp = givenUp(fixes, askRetireAll, "") != nil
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
	defer s.books.holdTurn()()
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
	case diskFull(err):
		return halt{err}
	case errors.Is(err, change.ErrNoOriginal):
		return FixSkip{Why: FixWhy(refusedTrash)}
	case errors.Is(err, change.ErrOccupied), errors.Is(err, change.ErrBlocked):
		return FixSkip{Why: FixWhy(refusedOccupied)}
	}
	return FixSkip{Why: FixWhy(refusedOther), Err: err.Error()}
}
