package change

import (
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Changes that only count together (the discs of an album) are asked for
// first, so that none is made if one of them cannot be.

// Check says why a change could not be previewed now; it stores nothing.
func (s *Service) Check(change model.Change) error {
	change = s.freeTrash(change)
	if err := s.check(change); err != nil {
		return err
	}
	return s.fits(change)
}

// CanUndo says why a change cannot be taken back now; it changes nothing.
func (s *Service) CanUndo(id int64) error {
	unlock, err := s.begin()
	if err != nil {
		return err
	}
	defer unlock()

	change, err := s.undoable(id)
	if err != nil {
		return err
	}
	return s.Check(plan.Reverse(change))
}
