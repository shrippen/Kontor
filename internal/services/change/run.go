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

// Newer returns the newest change that had better go back before these, or 0: it put a
// book around or into a folder one of them left, or took one from there. It hinders
// nothing.
func (s *Service) Newer(changes []model.Change) (int64, error) { return s.changes.Newer(changes) }

// LaterError is ErrChanged with the later change of the folder that still stands.
type LaterError struct{ ID int64 }

func (e *LaterError) Error() string {
	return fmt.Sprintf("%s: take change %d back first", ErrChanged, e.ID)
}
func (e *LaterError) Is(target error) bool { return target == ErrChanged }
