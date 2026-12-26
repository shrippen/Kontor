package change

import (
	"errors"

	"kontor/internal/model"
)

// fits refuses a change whose tags the writing would refuse.
func (s *Service) fits(change model.Change) error {
	for _, step := range change.Steps {
		place, ok := s.tried(change.Kind, step)
		if !ok {
			continue
		}
		fits := s.writer.Fits
		if step.Images == model.ImagesDrop {
			fits = s.writer.FitsBare
		}
		if err := fits(place, step.After); err != nil {
			return err
		}
	}
	return nil
}

// tried is the file a step of a preview is tried on, if it needs a try:
// every copy of an edit, those of a book that write tags, and those of an
// import of music that take the pictures out (E-18).
func (s *Service) tried(kind model.ChangeKind, step model.Step) (model.Place, bool) {
	switch {
	case step.Kind != model.StepCopy:
		return model.Place{}, false
	case kind == model.ChangeEdit:
		// The files of an edit still lie where it puts its copies.
		return step.To, true
	case kind != model.ChangeImport:
		return model.Place{}, false
	case s.changes.Library() != model.MusicLibrary:
		return step.From, len(step.After) > 0
	}
	return step.From, step.Images == model.ImagesDrop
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
	if errors.Is(err, ErrBusy) {
		return true, nil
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
