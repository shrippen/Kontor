package books

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// The owner moves one original to the trash, by the button of its row, or many
// in a run, each the same way (originals_run.go):
//
//	AskRetire ─► job: may it go, and is the disk as checked? ─► sums ─► Preview
//	─► Apply ─► under the lock of the writer: mayRetire asks all again
//
// mayRetire guards every such change, whoever has it applied.

// askRetire is the job that moves one original, by its name.
const askRetire jobs.Kind = "originals.retire"

// noRun is the run of an original moved by its own button: none.
const noRun int64 = 0

var (
	// ErrNoOriginal means the catalogue of backup has no original of that name.
	ErrNoOriginal = model.NotFound("no such original")
	// ErrNotReady means an original is not sure, or not checked as it is now.
	ErrNotReady = model.Unavailable("the original is not ready to go")
	// errBusy means that not all is read, so nothing is sure.
	errBusy = model.Unavailable("not all is read just now")
	// errDiffers means that the disk is not as the check saw it.
	errDiffers = model.Unavailable("changed since the check")
)

// RefuseWhy is why an original stayed; the texts are originals.refused.<why>.
type RefuseWhy string

const (
	refusedChanged RefuseWhy = "changed"
	refusedNotYet  RefuseWhy = "notready"
	refusedBusy    RefuseWhy = "busy"
	refusedGone    RefuseWhy = "gone"
	refusedOther   RefuseWhy = "other"
)

// Refusal is an original that was not moved.
type Refusal struct {
	Name string
	Why  RefuseWhy
	Err  string // of refusedOther
}

// Retirable is the original of a row, if it may go now as the database tells.
func (s *Service) Retirable(name string) (Match, error) {
	if s.backup == nil {
		return Match{}, ErrNoBackup
	}
	matches, err := s.matched()
	if err != nil {
		return Match{}, err
	}
	i := slices.IndexFunc(matches, func(m Match) bool { return m.Name == name })
	switch {
	case i < 0:
		return Match{}, ErrNoOriginal
	case !matches[i].MayGo():
		return Match{}, ErrNotReady
	}
	return matches[i], nil
}

// AskRetire queues moving an original to the trash. shown is the book the
// owner was told it became. Asked twice, the one that waits does it.
func (s *Service) AskRetire(name string, shown BookAt) error {
	if s.backup == nil {
		return ErrNoBackup
	}
	// Else two clicks at once both find none waiting.
	s.backup.asking.Lock()
	defer s.backup.asking.Unlock()

	switch {
	case s.in == nil || !s.in.Fixes.Serving():
		return ErrReadOnly
	case s.moving(name):
		return nil
	}

	match, err := s.Retirable(name)
	if errors.Is(err, ErrNoOriginal) {
		return s.retiredAlready(name)
	}
	if err != nil {
		return err
	}
	if match.Books[0] != shown {
		return ErrNotReady
	}
	s.backup.refused.Store(nil)
	return jobs.AddData(s.in.Fixes, askRetire, name, keptRetire{Book: shown, Seen: match.Seen}, s.retireKept)
}

// retireWork moves one original.
func (s *Service) retireWork(name string, shown BookAt) func(context.Context) error {
	return func(ctx context.Context) error {
		err := s.retire(ctx, name, shown, noRun)
		// A run that came first may have taken it: then it is done.
		if errors.Is(err, ErrNoOriginal) {
			err = s.retiredAlready(name)
		}
		if err != nil {
			s.backup.refused.Store(refusalOf(name, err))
		}
		s.warm()
		return err
	}
}

// retiredAlready is nil for a second press on an original that is gone by now.
func (s *Service) retiredAlready(name string) error {
	retired, err := s.backup.store.Retired()
	if err != nil || slices.Contains(retired, name) {
		return err
	}
	return ErrNoOriginal
}

func (s *Service) moving(name string) bool {
	return s.in != nil && s.in.Fixes.Busy(askRetire, name)
}

// movingAll is moving of all names at once, for who does not know them yet.
func (s *Service) movingAll() map[string]bool {
	out := map[string]bool{}
	if s.in == nil {
		return out
	}
	for _, job := range s.in.Fixes.List() {
		if job.Kind == askRetire {
			out[job.Key] = true
		}
	}
	return out
}

func refusalOf(name string, err error) *Refusal {
	out := &Refusal{Name: name, Why: refusedOther, Err: err.Error()}
	whys := map[RefuseWhy][]error{
		refusedChanged: {errDiffers, change.ErrChanged},
		refusedNotYet:  {ErrNotReady},
		refusedBusy:    {errBusy},
		refusedGone:    {ErrNoOriginal},
	}
	for why, known := range whys {
		if slices.ContainsFunc(known, func(one error) bool { return errors.Is(err, one) }) {
			return &Refusal{Name: name, Why: why}
		}
	}
	return out
}

// retire moves one original: one change in the library of the book, with the
// number of its run.
func (s *Service) retire(ctx context.Context, name string, shown BookAt, run int64) error {
	found, i, err := s.asChecked(ctx, name)
	if err != nil {
		return err
	}
	// The match may have changed while the job waited.
	if found.matches[i].Books[0] != shown {
		return ErrNotReady
	}
	lib := s.shelves[found.checks[name].Library]
	// Before the change is stored: it would stay planned for ever.
	if err := lib.Changes.Writable(); err != nil {
		return err
	}
	if err := s.backup.apart(); err != nil {
		return halt{err}
	}

	held, err := s.heldOf(ctx, found.originals[i])
	if err != nil {
		return err
	}
	planned, err := plan.Retire(name, held, time.Now())
	if err != nil {
		return err
	}
	planned.Run = run
	if planned, err = lib.Changes.Preview(planned, model.OriginOwner); err != nil {
		return err
	}
	return lib.Changes.Apply(planned.ID)
}

// heldOf are the files of an original with their sums; each is read once.
func (s *Service) heldOf(ctx context.Context, one model.Original) ([]plan.Held, error) {
	var out []plan.Held
	for _, file := range one.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		place := model.Place{Root: model.RootBackup, Rel: path.Join(one.Name, file.Name)}
		held := plan.Held{Name: file.Name}
		if one.Loose {
			place.Rel, held.Name = one.Name, ""
		}
		var err error
		if held.Sum, err = scan.SumAt(s.backup.folders, place); err != nil {
			return nil, err
		}
		out = append(out, held)
	}
	return out, nil
}

// mayRetire is asked under the lock of the writer, before the first step.
func (s *Service) mayRetire(planned model.Change) error {
	if s.backup == nil {
		return ErrNoBackup
	}
	if err := s.backup.apart(); err != nil {
		return err
	}
	name := strings.TrimPrefix(planned.Folder, model.Place{Root: model.RootBackup}.String())
	found, _, err := s.asChecked(context.Background(), name)
	if err != nil {
		return err
	}
	if found.checks[name].Library != planned.Library {
		return ErrNotReady
	}
	return nil
}

// asChecked compares what the database has, and then the disk: the original and
// the audio files of its book are those that were checked.
func (s *Service) asChecked(ctx context.Context, name string) (compared, int, error) {
	found, err := s.compare()
	if err != nil {
		return found, 0, err
	}
	// Not what was retired since the last scan: the catalogue still has it.
	left, err := s.backup.present(found.matches)
	if err != nil {
		return found, 0, err
	}
	i := found.index(name)
	switch {
	case i < 0, !slices.ContainsFunc(left, func(m Match) bool { return m.Name == name }):
		return found, i, ErrNoOriginal
	case !found.matches[i].MayGo() && found.all != allRead:
		return found, i, errBusy
	case !found.matches[i].MayGo():
		return found, i, ErrNotReady
	}

	// An empty mount point is no change of the files.
	if err := mounted(s.backup.folders, model.RootBackup); err != nil {
		return found, i, err
	}
	same, err := s.asCatalogued(ctx, found.originals[i])
	if err != nil {
		return found, i, err
	}
	if !same {
		return found, i, s.differs(name, "")
	}

	check := found.checks[name]
	same, err = s.shelves[check.Library].asMeasured(check)
	if err != nil {
		return found, i, err
	}
	if !same {
		return found, i, s.differs(name, check.Library)
	}
	return found, i, nil
}

// differs forgets the check, so that the next run does it again, and has the
// library of a book that differs read.
func (s *Service) differs(name, library string) error {
	err := s.backup.store.PutCheck(model.OriginalCheck{Name: name, Verdict: model.CheckOpen, At: time.Now()})
	if err != nil {
		return err
	}
	if library != "" && s.backup.rescan != nil {
		s.backup.rescan(library)
	}
	return fmt.Errorf("%w: %s", errDiffers, name)
}

// asMeasured says whether a book has the audio files of the check, by size and
// times: none is gone, changed or new.
func (l *shelf) asMeasured(check model.OriginalCheck) (bool, error) {
	now, err := l.soundThere(check.Folder)
	if errors.Is(err, fs.ErrNotExist) {
		return false, mounted(l.Folders, model.RootLibrary)
	}
	if err != nil {
		return false, err
	}
	var then []model.File
	for _, one := range check.M4B {
		then = append(then, one.File)
	}
	slices.SortFunc(then, func(a, b model.File) int { return strings.Compare(a.Name, b.Name) })
	return slices.EqualFunc(now, then, sameFile), nil
}

// soundThere are the audio files of a book on the disk, those of its discs
// included, by name.
func (l *shelf) soundThere(folder string) ([]model.File, error) {
	dirs, list, _, err := scan.Level(l.Folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if folder == "." || !IsDisc(dir) {
			continue
		}
		_, below, _, err := scan.Level(l.Folders, model.Place{Root: model.RootLibrary, Rel: path.Join(folder, dir)})
		if err != nil {
			return nil, err
		}
		for _, file := range below {
			file.Name = path.Join(dir, file.Name)
			list = append(list, file)
		}
	}
	return soundOf(list), nil
}
