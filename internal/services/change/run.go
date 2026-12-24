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

// LaterError is ErrChanged with the later change that still stands: of the folder, or
// of one around or in that a book is to go back to.
type LaterError struct{ ID int64 }

func (e *LaterError) Error() string {
	return fmt.Sprintf("%s: take change %d back first", ErrChanged, e.ID)
}
func (e *LaterError) Is(target error) bool { return target == ErrChanged }
