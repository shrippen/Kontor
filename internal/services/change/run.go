package change

import (
	"fmt"

	"kontor/internal/model"
)

// Many changes of one order of the owner are a run: each has its number.

// NextRun is the number for the changes of a new run of the library.
func (s *Service) NextRun() (int64, error) { return s.changes.NextRun() }

// OfRun returns the changes of a run that still stand, newest first, without
// their steps.
func (s *Service) OfRun(run int64) ([]model.Change, error) { return s.changes.OfRun(run) }

// Newer returns the newest change that had better go back before these, or 0. It hinders
// nothing: see repos.Changes.
func (s *Service) Newer(changes []model.Change) (int64, error) { return s.changes.Newer(changes) }

// Took returns the later change that took a file from where this one left it, or 0.
func (s *Service) Took(change model.Change, file, sum string) (int64, error) {
	return s.changes.Took(change.ID, file, sum)
}

// newest makes sure no later change of its folder stands, unless the files alone decide.
func (s *Service) newest(change model.Change) error {
	if change.Kind.ByFiles() {
		return nil
	}
	later, err := s.changes.Later(change)
	if err != nil || later == 0 {
		return err
	}
	return &LaterError{ID: later}
}

// LaterError is ErrChanged with the later change of the folder that still stands.
type LaterError struct{ ID int64 }

func (e *LaterError) Error() string {
	return fmt.Sprintf("%s: take change %d back first", ErrChanged, e.ID)
}
func (e *LaterError) Is(target error) bool { return target == ErrChanged }
