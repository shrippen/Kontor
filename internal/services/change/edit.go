package change

import (
	"errors"
	"io/fs"

	"kontor/internal/model"
)

// fits refuses an edit or a book whose tags the writing would refuse.
func (s *Service) fits(change model.Change) error {
	book := change.Kind == model.ChangeImport && s.changes.Library() != model.MusicLibrary
	if change.Kind != model.ChangeEdit && !book {
		return nil
	}
	for _, step := range change.Steps {
		if step.Kind != model.StepCopy || (book && len(step.After) == 0) {
			continue
		}
		// The files of an edit still lie where it puts its copies.
		place := step.To
		if book {
			place = step.From
		}
		if err := s.writer.Fits(place, step.After); err != nil {
			return err
		}
	}
	return nil
}

// Joined returns the files of RootWork that changes which are not over still
// need, of whatever library.
func (s *Service) Joined() ([]string, error) { return s.changes.Joined() }

// Unfinished says whether a change of this library is not over: files may be
// on their way.
func (s *Service) Unfinished() (bool, error) {
	open, err := s.changes.Open()
	return len(open) > 0, err
}

// Running says whether a writer is at work right now, of this process or
// another: only who holds the lock carries out a change or takes one back. An
// open change nobody works on stays as it is, until the next one repairs it.
func (s *Service) Running() (bool, error) {
	err := s.writer.Idle()
	switch {
	case errors.Is(err, ErrBusy):
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil // no disk, so nobody writes
	}
	return false, err
}

// PlannedEdit returns the newest preview of an edit of a library folder,
// with its steps as Get gives them; the zero change when there is none, or
// the folder was changed since.
func (s *Service) PlannedEdit(folder string) (model.Change, error) {
	id, err := s.changes.PlannedEdit(folder)
	if err != nil || id == 0 {
		return model.Change{}, err
	}
	return s.changes.Get(id)
}
