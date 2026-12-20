// Package change is the only way to alter music files.
//
//	Preview ─► Apply ─┬─► applied ─► Undo (a change like any other)
//	                  └─► a step fails ─► all steps taken back ─► failed
//
// Files are altered before the log says so. After a crash the files
// themselves tell how far a change got, and Repair finishes it.
package change

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/wrkit"
)

var (
	// ErrChanged means the files are no longer what the change expects.
	ErrChanged = errors.New("files changed since")
	// ErrTaken means another album has the folder.
	ErrTaken = errors.New("the library has this folder already")
	// ErrState means the change is not in the state the action needs.
	ErrState = errors.New("not possible in this state")
)

// Writer is what carries out steps (files/apply); tests let it fail.
type Writer interface {
	Lock() (unlock func(), err error)
	Status(model.Step) (apply.Status, error)
	Do(model.Step) error
	Clean(model.Step) error
}

// Service previews, applies and takes back changes.
type Service struct {
	changes *repos.Changes
	writer  Writer
	folders files.Folders
}

// New returns the service.
func New(changes *repos.Changes, writer Writer, folders files.Folders) *Service {
	return &Service{changes: changes, writer: writer, folders: folders}
}

// Preview checks a plan against the files and stores it. No file changes.
func (s *Service) Preview(change model.Change) (model.Change, error) {
	if err := s.check(change); err != nil {
		return change, err
	}
	change.Created = time.Now()

	id, err := s.changes.Add(change)
	change.ID = id
	return change, err
}

// Get returns one change with its steps.
func (s *Service) Get(id int64) (model.Change, error) { return s.changes.Get(id) }

// List returns the newest changes first.
func (s *Service) List(limit int) ([]model.Change, error) { return s.changes.List(limit) }

// Apply carries out a planned change, all of it or nothing.
func (s *Service) Apply(id int64) error {
	unlock, err := s.writer.Lock()
	if err != nil {
		return err
	}
	defer unlock()

	return s.applyLocked(id)
}

// Undo takes an applied change back and returns the change that did it.
func (s *Service) Undo(id int64) (model.Change, error) {
	unlock, err := s.writer.Lock()
	if err != nil {
		return model.Change{}, err
	}
	defer unlock()

	change, err := s.changes.Get(id)
	if err != nil {
		return change, err
	}
	if change.State != model.StateApplied || change.Kind == model.ChangeUndo {
		return change, fmt.Errorf("undo %s %d (%s): %w", change.Kind, id, change.State, ErrState)
	}

	reverse, err := s.Preview(plan.Reverse(change))
	if err != nil {
		return reverse, err
	}
	return reverse, s.applyLocked(reverse.ID)
}

// Repair finishes the changes a crash interrupted. It runs at the start,
// before anything else may write.
func (s *Service) Repair() error {
	ids, err := s.changes.Running()
	if err != nil || len(ids) == 0 {
		return err
	}

	unlock, err := s.writer.Lock()
	if err != nil {
		return err
	}
	defer unlock()

	// Read again: another process may have been at work until now.
	if ids, err = s.changes.Running(); err != nil {
		return err
	}

	var errs []error
	for _, id := range ids {
		change, err := s.changes.Get(id)
		if err != nil {
			return err
		}
		errs = append(errs, s.run(change))
	}
	return errors.Join(errs...)
}

func (s *Service) applyLocked(id int64) error {
	change, err := s.changes.Get(id)
	if err != nil {
		return err
	}
	if change.State != model.StatePlanned {
		return fmt.Errorf("apply change %d (%s): %w", id, change.State, ErrState)
	}
	if err := s.check(change); err != nil {
		return err
	}

	if err := s.changes.SetState(id, model.StateRunning, ""); err != nil {
		return err
	}
	return s.run(change)
}

// check makes sure no step has been done and no file was touched.
func (s *Service) check(change model.Change) error {
	if change.Kind == model.ChangeImport {
		taken, err := scan.Exists(s.folders, model.Place{Root: model.RootLibrary, Rel: change.Folder})
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: %s", ErrTaken, change.Folder)
		}
	}

	for _, step := range change.Steps {
		status, err := s.writer.Status(step)
		if err != nil {
			return err
		}
		if status != apply.Before {
			return fmt.Errorf("%w: %s to %s", ErrChanged, step.From, step.To)
		}
	}
	return nil
}

// run does what is left of a running change. The log is not trusted: the
// files say which steps are done.
func (s *Service) run(change model.Change) error {
	for seq, step := range change.Steps {
		if err := s.advance(step); err != nil {
			return s.takeBack(change, err)
		}
		if err := s.changes.MarkDone(change.ID, seq); err != nil {
			return err
		}
	}

	album, err := s.album(change.Folder)
	if err != nil {
		return err
	}
	return s.changes.Finish(change, album)
}

func (s *Service) advance(step model.Step) error {
	status, err := s.writer.Status(step)
	if err != nil {
		return err
	}
	switch status {
	case apply.After:
		return nil
	case apply.Before:
		return s.writer.Do(step)
	default:
		return fmt.Errorf("%w: %s", ErrChanged, step.To)
	}
}

// takeBack reverses what a failed change did. If that fails too, the change
// is stuck and needs the owner.
func (s *Service) takeBack(change model.Change, cause error) error {
	for _, step := range slices.Backward(change.Steps) {
		if err := s.reverse(change.ID, step); err != nil {
			both := fmt.Errorf("%w; taking it back failed: %w", cause, err)
			return errors.Join(both, s.changes.SetState(change.ID, model.StateStuck, both.Error()))
		}
	}
	return errors.Join(cause, s.changes.SetState(change.ID, model.StateFailed, cause.Error()))
}

func (s *Service) reverse(id int64, step model.Step) error {
	status, err := s.writer.Status(step)
	if err != nil {
		return err
	}
	switch status {
	case apply.Before:
		return s.writer.Clean(step)
	case apply.After:
		return s.writer.Do(plan.ReverseStep(id, step))
	default:
		return fmt.Errorf("%w: %s", ErrChanged, step.To)
	}
}

// album reads the catalogue row of a folder from its files; nil if gone.
func (s *Service) album(folder string) (*model.Album, error) {
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(found.Tracks) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	tags := found.Tracks[0].Tags
	return &model.Album{
		Folder:    folder,
		Artist:    wrkit.Get(tags, model.TagAlbumArtist),
		Title:     wrkit.Get(tags, model.TagAlbum),
		Year:      paths.Year(tags),
		Type:      wrkit.Get(tags, model.TagReleaseType),
		ReleaseID: wrkit.Get(tags, model.TagReleaseID),
		Tracks:    len(found.Tracks),
	}, nil
}
