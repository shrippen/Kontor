package change

import (
	"errors"

	"kontor/internal/model"
)

// UndoUnlessDone undoes one change of a run that is taken back. If the owner
// did it meanwhile, it is done.
func (s *Service) UndoUnlessDone(id int64) error {
	_, err := s.Undo(id)
	if !errors.Is(err, ErrState) {
		return err
	}
	if made, get := s.Get(id); get == nil && made.State == model.StateUndone {
		return nil
	}
	return err
}
