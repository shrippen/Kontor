// Package change is the only way to alter music files.
//
//	Preview ─► Apply ─┬─► applied ─► Undo (a change like any other)
//	                  └─► a step fails ─► reverting ─┬─► failed (as before)
//	                                                 └─► stuck ─► Retry
//
// Files are altered before the log says so. After a crash the files
// themselves tell how far a change got, and Repair finishes it.
package change

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
)

var (
	// ErrChanged means the files are no longer what the change expects.
	ErrChanged = errors.New("files changed since")
	// ErrTaken means another album has the folder.
	ErrTaken = errors.New("the library has this folder already")
	// ErrOccupied means the folder a shelved folder would go to is there.
	ErrOccupied = errors.New("the target folder exists already")
	// ErrState means the change is not in the state the action needs.
	ErrState = errors.New("not possible in this state")
	// ErrImported means another import took these inbox files already.
	ErrImported = errors.New("this album was imported already")
	// ErrLibrary means the folder is not the library these changes belong
	// to, e.g. the empty mount point of a disk that is not there.
	ErrLibrary = errors.New("this is not the library Kontor knows; is it mounted?")
	// ErrUnfinished means an earlier change of the same album is still open.
	ErrUnfinished = errors.New("an earlier change of this album comes first")
	// ErrOutdated means the preview would leave the originals in the inbox.
	ErrOutdated = errors.New("this preview was made before an import took the files out of the inbox; make a new one")
	// ErrNoOriginal means an original cannot come back: the trash was
	// emptied or the file in it changed.
	ErrNoOriginal = errors.New("the original is no longer in the trash as Kontor put it there")
	// ErrBlocked means a file lies where an original would go back.
	ErrBlocked = errors.New("another file is where the original would go back")
	// ErrCopy means a copy that should be the original is not.
	ErrCopy = errors.New("the copy differs from the original (disk damaged?)")
	// errCatalogue means the change is done, but the album it leaves behind
	// cannot be read into the catalogue.
	errCatalogue = errors.New("the change is done, but the folder cannot be read")
	// errForeign means a change came to the service of another library, for
	// which its folders are others.
	errForeign = errors.New("this change belongs to another library")
	// errNoMark means a library with a name was not adopted under it yet.
	errNoMark = errors.New("this library was not adopted under its name yet")
	// ErrNewLibrary means it is not clear that the empty folder is meant.
	ErrNewLibrary = errors.New("the library is empty; if that is right, run \"kontor adopt\" once")
)

// TakenError is ErrTaken with the folder of the other album.
type TakenError struct{ Folder string }

func (e *TakenError) Error() string        { return ErrTaken.Error() + ": " + e.Folder }
func (e *TakenError) Is(target error) bool { return target == ErrTaken }

// UnfitError means the tags of a file cannot be written.
type UnfitError = apply.UnfitError

// Writer is what carries out steps (files/apply); tests let it fail.
type Writer interface {
	locks // Lock and TryLock
	Hold() (unlock func(), err error)
	Trashable(root model.Root) error
	Mark() (string, error)
	SetMark(mark string) error
	Status(model.Step) (apply.Status, error)
	Sum(model.Place) (string, error)
	Fits(model.Place, model.Tags) error
	Do(model.Step) error
	Clean(model.Step) error
	Receive() (*apply.Incoming, error)
}

// Service previews, applies and takes back the changes of one library, that
// of its store (repos.Changes).
type Service struct {
	changes *repos.Changes
	marks   *repos.Mark
	writer  Writer
	folders files.Folders
	applied func(folders []string)
	guard   func(model.Change) error // see Guard; nil: nothing is asked
	music   *Service                 // see Require; nil: nothing else is needed
}

// New returns the service.
func New(changes *repos.Changes, mark *repos.Mark, writer Writer, folders files.Folders) *Service {
	return &Service{changes: changes, marks: mark, writer: writer, folders: folders}
}

// OnApplied has tell called with the library folders of every change that
// altered the library or was taken back. It runs under the lock and must not block. Set it
// before the first change.
func (s *Service) OnApplied(tell func(folders []string)) { s.applied = tell }

// Guard has allow called with every planned change that is to be carried out,
// whoever asks for it; an error refuses it. A repair, which finishes what was
// allowed, and an undo are not asked about. Set it before the first change.
func (s *Service) Guard(allow func(model.Change) error) { s.guard = allow }

func (s *Service) announce(change model.Change) {
	if s.applied == nil || !touchesLibrary(change) {
		return
	}
	folders := []string{change.Folder}
	if change.Replaces != "" && change.Replaces != change.Folder {
		folders = append(folders, change.Replaces)
	}
	s.applied(folders)
}

// Preview checks a plan against the files and stores it, marked with who
// asked for it. No file changes.
func (s *Service) Preview(change model.Change, origin model.ChangeOrigin) (model.Change, error) {
	change, err := plan.FreeTrash(change, func(place model.Place) (bool, error) { return scan.Exists(s.folders, place) })
	if err != nil {
		return change, err
	}
	if err := s.check(change); err != nil {
		return change, err
	}
	if err := s.fits(change); err != nil {
		return change, err
	}
	change.Library = s.changes.Library()
	change.Origin = origin
	change.Created = time.Now()

	id, err := s.changes.Add(change)
	change.ID = id
	return change, err
}

// Get returns one change of any library with its steps, without their Content.
func (s *Service) Get(id int64) (model.Change, error) { return s.changes.Get(id) }

// once refuses an import of inbox files another import took already and
// whose album is still in the library: an old preview must not bring the
// album in a second time. Once the owner removed that album by hand, it
// may come in again. What another library took counts always: its folder
// cannot be looked at from here.
func (s *Service) once(change model.Change) error {
	if change.Kind != model.ChangeImport {
		return nil
	}
	others, err := s.changes.Imported(change)
	if err != nil {
		return err
	}
	for _, other := range others {
		if other.Library != change.Library {
			return fmt.Errorf("%w: %s (change %d)", ErrImported, other.Folder, other.ID)
		}
		folder, err := s.changes.MovedTo(other.ID, other.Folder)
		if err != nil {
			return err
		}
		there, err := scan.Taken(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
		if err != nil {
			return err
		}
		if there {
			return fmt.Errorf("%w: %s", ErrImported, folder)
		}
	}
	return nil
}

// Unwritable says whether err is about the library as a whole (not the
// known one, not mounted, read-only), not about one album.
func Unwritable(err error) bool {
	return errors.Is(err, ErrLibrary) || errors.Is(err, ErrNewLibrary) || errors.Is(err, errNoMark) ||
		errors.Is(err, apply.ErrFolder) || errors.Is(err, apply.ErrReadOnly)
}

// Writable says whether a change may run now: the library is the known
// one and no other writer holds it long.
func (s *Service) Writable() error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	unlock()
	return nil
}

// Tried returns the import, or the change that is not over, that holds an
// inbox folder and its state, or 0 when what lies there is new; "undone" also for a folder the undo of a
// trash or a move brought back.
func (s *Service) Tried(folder string) (int64, model.ChangeState, error) {
	return s.changes.Tried(folder)
}

// TriedStates returns the state Tried gives for many folders at once; a
// folder with a new album is missing.
func (s *Service) TriedStates(folders []string) (map[string]model.ChangeState, error) {
	return s.changes.TriedStates(folders)
}

// Planned returns the newest import of the owner from an inbox folder that is only
// planned, with its steps as Get gives them; the zero change when there is none.
func (s *Service) Planned(folder string) (model.Change, error) {
	id, err := s.changes.Planned(folder)
	if err != nil || id == 0 {
		return model.Change{}, err
	}
	return s.changes.Get(id)
}

// List returns the newest changes of all libraries first.
func (s *Service) List(limit int) ([]model.Change, error) { return s.changes.List(limit) }

// Apply carries out a planned change, all of it or nothing.
func (s *Service) Apply(id int64) error {
	unlock, err := s.begin()
	if err != nil {
		return err
	}
	defer unlock()

	return s.applyLocked(id)
}

// Undo takes an applied change back and returns the change that did it.
func (s *Service) Undo(id int64) (model.Change, error) {
	unlock, err := s.begin()
	if err != nil {
		return model.Change{}, err
	}
	defer unlock()

	change, err := s.changes.Get(id)
	if err != nil {
		return change, err
	}
	if err := s.own(change); err != nil {
		return change, err
	}
	if err := s.freeAll(change); err != nil {
		return change, err
	}
	if change.State != model.StateApplied || change.Kind == model.ChangeUndo {
		return change, fmt.Errorf("undo %s %d (%s): %w", change.Kind, id, change.State, ErrState)
	}

	if err := s.newest(change); err != nil {
		return change, err
	}
	if err := s.way(change); err != nil {
		return change, err
	}

	reverse, err := s.Preview(plan.Reverse(change), model.OriginOwner)
	if err != nil {
		return reverse, err
	}
	return reverse, s.applyLocked(reverse.ID)
}

// Retry goes on taking back a stuck change, once the owner has removed what
// was in the way.
func (s *Service) Retry(id int64) error {
	unlock, err := s.begin()
	if err != nil {
		return err
	}
	defer unlock()

	change, err := s.changes.Full(id)
	if err != nil {
		return err
	}
	if err := s.own(change); err != nil {
		return err
	}
	if change.State != model.StateStuck {
		return fmt.Errorf("retry change %d (%s): %w", id, change.State, ErrState)
	}
	return s.takeBack(change)
}

// Repair finishes the changes a crash interrupted. It runs at the start; any
// other writing repairs first by itself.
func (s *Service) Repair() error {
	ids, err := s.changes.Unfinished()
	if err != nil || len(ids) == 0 {
		return err
	}

	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()

	return s.repairLocked()
}

// begin locks and repairs. What cannot be repaired now blocks only its own
// album, see free.
func (s *Service) begin() (unlock func(), err error) {
	if unlock, err = s.lock(); err != nil {
		return nil, err
	}

	if err := s.repairLocked(); err != nil {
		slog.Error("an interrupted change was not finished, see \"kontor changes\"", "err", err)
	}
	return unlock, nil
}

// Alone runs fn while no change runs, in this process or another: a scan
// that reads the library while an import moves it would drop the album.
// Read-only, no change runs, and fn runs at once.
func (s *Service) Alone(fn func() error) error {
	unlock, err := s.writer.Lock()
	if errors.Is(err, apply.ErrReadOnly) {
		return fn()
	}
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// lock waits for other writers and makes sure this is the right library. The
// first time it marks the library.
func (s *Service) lock() (unlock func(), err error) {
	if err := s.needed(); err != nil {
		return nil, err
	}
	if unlock, err = s.writer.Lock(); err != nil {
		return nil, err
	}
	if err := s.identify(); err != nil {
		unlock()
		return nil, s.named(err)
	}
	return unlock, nil
}

func (s *Service) repairLocked() error {
	ids, err := s.changes.Unfinished()
	if err != nil {
		return err
	}

	var errs []error
	for _, id := range ids {
		change, err := s.changes.Full(id)
		if err != nil {
			return err
		}
		if change.State == model.StateReverting {
			errs = append(errs, s.takeBack(change))
			continue
		}
		if err := s.clean(change); err != nil {
			errs = append(errs, s.giveUp(change, err))
			continue
		}
		err = s.run(change)
		if errors.Is(err, errCatalogue) {
			slog.Warn("an interrupted change is done now", "change", id, "err", err)
			continue
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// clean clears up after the step a crash interrupted; only then the files
// tell how far the change got.
func (s *Service) clean(change model.Change) error {
	for _, step := range change.Steps {
		if err := s.writer.Clean(step); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) applyLocked(id int64) error {
	change, err := s.changes.Full(id)
	if err != nil {
		return err
	}
	if err := s.own(change); err != nil {
		return err
	}
	if change.State != model.StatePlanned {
		return fmt.Errorf("apply change %d (%s): %w", id, change.State, ErrState)
	}
	if s.guard != nil && change.Kind != model.ChangeUndo {
		if err := s.guard(change); err != nil {
			return fmt.Errorf("apply change %d: %w", id, err)
		}
	}
	// Never half: an old preview is planned anew, not carried out.
	if change.Kind == model.ChangeImport && !plan.Cleared(change) {
		return fmt.Errorf("apply change %d: %w", id, ErrOutdated)
	}
	if err := s.freeAll(change); err != nil {
		return err
	}
	if err := s.check(change); err != nil {
		return err
	}
	if err := s.once(change); err != nil {
		return err
	}
	// Else all is copied first, and then taken back.
	if slices.ContainsFunc(change.Steps, crossing) {
		if err := s.writer.Trashable(model.RootInbox); err != nil {
			return err
		}
	}

	if err := s.changes.SetState(id, model.StateRunning, ""); err != nil {
		return err
	}
	return s.run(change)
}

// crossing says whether a step takes a file from the inbox to the trash or
// back.
func crossing(step model.Step) bool {
	return plan.Clearing(step) || (step.From.Root == model.RootTrash && step.To.Root == model.RootInbox)
}

// check makes sure no step has been done and no file was touched.
func (s *Service) check(change model.Change) error {
	if err := s.vacant(change); err != nil {
		return err
	}

	// A step may put a file where an earlier step of the change takes one
	// away: a new file in the place of the old one, or the old one back.
	// Or copy the file an earlier step puts in the trash (an edit).
	emptied, landed := map[model.Place]bool{}, map[model.Place]string{}
	for _, step := range change.Steps {
		if sum, ok := landed[step.From]; ok && sum == step.FromSum && emptied[step.To] {
			continue
		}
		if err := s.untouched(step, emptied[step.To]); err != nil {
			return err
		}
		if step.Kind == model.StepMove {
			emptied[step.From], landed[step.To] = true, step.FromSum
		}
	}
	return nil
}

// untouched makes sure a step has not been done. Its target is where
// another step of the change takes a file away (emptied): it is there now,
// and the step is only checked at its source.
func (s *Service) untouched(step model.Step, emptied bool) error {
	if !emptied {
		status, err := s.writer.Status(step)
		if err != nil {
			return err
		}
		if status == apply.Before {
			return nil
		}
		if step.From.Root == model.RootTrash && step.To.Root == model.RootInbox {
			return s.unrestorable(step)
		}
		return fmt.Errorf("%w: %s to %s", ErrChanged, step.From, step.To)
	}

	// A written file has no source.
	if step.Kind == model.StepWrite {
		return nil
	}
	sum, err := s.writer.Sum(step.From)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && sum != step.FromSum) {
		if step.From.Root == model.RootTrash {
			return fmt.Errorf("%w: %w: %s", ErrChanged, ErrNoOriginal, step.From)
		}
		return fmt.Errorf("%w: %s to %s", ErrChanged, step.From, step.To)
	}
	return err
}

// unrestorable says why an original cannot come back from the trash.
func (s *Service) unrestorable(step model.Step) error {
	sum, err := s.writer.Sum(step.From)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && sum != step.FromSum) {
		return fmt.Errorf("%w: %w: %s", ErrChanged, ErrNoOriginal, step.From)
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: %w: %s", ErrChanged, ErrBlocked, step.To)
}

// vacant makes sure the folder an import or a shelve creates holds no file,
// the folder an import joins is as the preview saw it, and the folder an
// import replaces, or a book comes from, holds exactly the files it takes.
func (s *Service) vacant(change model.Change) error {
	switch change.Kind {
	case model.ChangeImport:
		// A book takes its whole folder: a part that came since would be
		// missing in it. An album of the music leaves what it does not take.
		if s.changes.Library() != model.MusicLibrary {
			folder, names := plan.Drained(change)
			if err := s.holds(model.Place{Root: model.RootInbox, Rel: folder}, names); err != nil {
				return err
			}
		}
		return s.vacantImport(change)
	case model.ChangeMove:
		return s.vacantMove(change)
	case model.ChangeShelve, model.ChangeUndo:
		if change.Moves() {
			return s.vacantMove(change)
		}
		if change.Kind == model.ChangeUndo && change.Replaces != "" {
			return s.vacantUndo(change)
		}
		return s.unoccupied(plan.Landings(change))
	}
	return nil
}

// unoccupied makes sure no file is in any of the folders.
func (s *Service) unoccupied(places []model.Place) error {
	for _, place := range places {
		taken, err := scan.Taken(s.folders, place)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: %s", ErrOccupied, place)
		}
	}
	return nil
}

func (s *Service) vacantImport(change model.Change) error {
	if len(change.Joins) > 0 {
		return s.vacantJoin(change)
	}
	taken, err := scan.Taken(s.folders, model.Place{Root: model.RootLibrary, Rel: change.Folder})
	if err != nil {
		return err
	}
	if taken && change.Folder != change.Replaces {
		return &TakenError{Folder: change.Folder}
	}
	if change.Replaces == "" {
		return nil
	}

	return s.sameFiles(change)
}

// sameFiles makes sure the folder a replacement or its undo moves files
// out of holds exactly those files: a file that came since would be put in
// the trash unseen.
func (s *Service) sameFiles(change model.Change) error {
	return s.holds(model.Place{Root: model.RootLibrary, Rel: change.Replaces}, plan.Vacated(change))
}

// holds makes sure a folder has these files, no more and no fewer.
func (s *Service) holds(folder model.Place, planned []string) error {
	names, err := scan.Names(s.folders, folder)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is gone", ErrChanged, folder.Rel)
	}
	if err != nil {
		return err
	}
	if !slices.Equal(slices.Sorted(slices.Values(names)), slices.Sorted(slices.Values(planned))) {
		return fmt.Errorf("%w: the files of %s differ from the preview", ErrChanged, folder.Rel)
	}
	return nil
}

// vacantUndo makes sure an undo of a replacement finds the old folder as
// the replacement left it: the new album alone where both share a folder,
// else nothing at all.
func (s *Service) vacantUndo(change model.Change) error {
	if change.Replaces == change.Folder {
		return s.sameFiles(change)
	}
	place := model.Place{Root: model.RootLibrary, Rel: change.Replaces}
	taken, err := scan.Taken(s.folders, place)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%w: %s", ErrOccupied, place)
	}
	return nil
}

// run does what is left of a running change. The log is not trusted: the
// files say which steps are done.
func (s *Service) run(change model.Change) error {
	for seq := range change.Steps {
		step := &change.Steps[seq]
		step.Depth = change.DepthOf(*step)
		if err := s.advance(step); err != nil {
			return s.giveUp(change, err)
		}
		if err := s.changes.MarkDone(change.ID, seq, step.ToSum); err != nil {
			return err
		}
	}
	if err := s.leftNone(change); err != nil {
		return s.giveUp(change, err)
	}

	// A change of inbox and trash leaves the catalogue as it is.
	if !touchesLibrary(change) {
		return s.changes.End(change)
	}
	// The catalogue is that of the music.
	if change.Library != model.MusicLibrary {
		if err := s.changes.End(change); err != nil {
			return err
		}
		s.announce(change)
		return nil
	}

	// A broken file of someone else must not keep the change open.
	entry, unread := s.entry(change.Folder)
	var replaced *model.Entry
	if change.Replaces != "" && change.Replaces != change.Folder {
		var unreadOld error
		replaced, unreadOld = s.entry(change.Replaces)
		unread = errors.Join(unread, unreadOld)
	}
	if err := s.changes.Finish(change, entry, replaced, time.Now()); err != nil {
		return err
	}
	s.announce(change)
	if unread != nil {
		return fmt.Errorf("%w: %w", errCatalogue, unread)
	}
	return nil
}

// touchesLibrary says whether a step reads or writes the library; a
// shelve and its undo do not.
func touchesLibrary(change model.Change) bool {
	return slices.ContainsFunc(change.Steps, func(step model.Step) bool {
		return step.From.Root == model.RootLibrary || step.To.Root == model.RootLibrary
	})
}

// advance does a step if needed and notes the hash of what is there now.
func (s *Service) advance(step *model.Step) error {
	status, err := s.writer.Status(*step)
	if err != nil {
		return err
	}
	switch status {
	case apply.Before:
		if err := s.writer.Do(*step); err != nil {
			return err
		}
	case apply.After:
	default:
		return fmt.Errorf("%w: %s to %s", ErrChanged, step.From, step.To)
	}

	if step.ToSum, err = s.writer.Sum(step.To); err != nil {
		return err
	}
	// The original may leave the inbox next.
	plain := step.Kind == model.StepCopy && len(step.After) == 0 && step.Images != model.ImagesDrop
	if plain && step.ToSum != step.FromSum {
		return fmt.Errorf("%w: %s", ErrCopy, step.To)
	}
	return nil
}

// giveUp turns a change around. From here on it only goes back, also after
// a crash.
func (s *Service) giveUp(change model.Change, cause error) error {
	change.Note = cause.Error()
	if err := s.changes.SetState(change.ID, model.StateReverting, change.Note); err != nil {
		return errors.Join(cause, err)
	}
	return errors.Join(cause, s.takeBack(change))
}

// takeBack reverses every step that was done, also if one of them cannot
// be. What cannot be reversed stays, and the change is stuck until the owner
// asks for a retry. An error of the disk leaves the change as it is: the
// next repair tries again.
func (s *Service) takeBack(change model.Change) error {
	var blocked, broken []error
	for seq := len(change.Steps) - 1; seq >= 0; seq-- {
		err := s.reverse(change, seq)
		if errors.Is(err, ErrChanged) || errors.Is(err, apply.ErrExists) {
			blocked = append(blocked, err)
			continue
		}
		broken = append(broken, err)
	}
	if err := errors.Join(broken...); err != nil {
		return err
	}

	if len(blocked) == 0 {
		// The files are back, but what was there half-done may have been read.
		s.announce(change)
		return s.changes.SetState(change.ID, model.StateFailed, change.Note)
	}
	why := errors.Join(blocked...)
	return errors.Join(why, s.changes.SetState(change.ID, model.StateStuck, why.Error()))
}

func (s *Service) reverse(change model.Change, seq int) error {
	step := change.Steps[seq]
	step.Depth = change.DepthOf(step)
	// The step, or an earlier try to reverse it, may have broken off.
	err := errors.Join(s.writer.Clean(step), s.writer.Clean(plan.ReverseStep(change, step)))
	if errors.Is(err, files.ErrOutside) {
		// A link out of the folders came meanwhile: the owner removes it.
		return fmt.Errorf("%w: %w", ErrChanged, err)
	}
	if err != nil {
		return err
	}
	status, err := s.writer.Status(step)
	if errors.Is(err, apply.ErrLink) {
		// A link is never moved: this step has done nothing.
		return nil
	}
	if err != nil {
		return err
	}

	// The file at To is the one an earlier step is to take away, and has
	// not yet: this step has done nothing.
	if status == apply.Foreign && emptiedBefore(change, seq) {
		return nil
	}
	switch status {
	case apply.Before, apply.Lost:
		return nil
	case apply.After:
		if step.ToSum == "" {
			if step.ToSum, err = s.writer.Sum(step.To); err != nil {
				return err
			}
		}
		return s.writer.Do(plan.ReverseStep(change, step))
	default:
		return fmt.Errorf("%w: %s is in the way", ErrChanged, step.To)
	}
}

// emptiedBefore says whether a step before seq moves the file away from
// where step seq puts its own.
func emptiedBefore(change model.Change, seq int) bool {
	return slices.ContainsFunc(change.Steps[:seq], func(step model.Step) bool {
		return step.Kind == model.StepMove && step.From == change.Steps[seq].To
	})
}

// entry reads the catalogue entry of a folder from its files, with its cover;
// nil if gone. A cover that cannot be read is read by the next scan.
func (s *Service) entry(folder string) (*model.Entry, error) {
	found, err := scan.Here(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(found.Tracks) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entry := checks.Entry(found)
	if entry.Cover, err = scan.AlbumCover(s.folders, entry); err != nil {
		slog.Warn("cover", "folder", folder, "err", err)
	}
	return &entry, nil
}
