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

// DoneOfRun is OfRun with those taken back since: all a run has done.
func (s *Service) DoneOfRun(run int64) ([]model.Change, error) { return s.changes.DoneOfRun(run) }

// Ended counts the changes that altered the library: with a number the catalogue was read
// at, it tells whether it is older than they are.
func (s *Service) Ended() (int64, error) { return s.changes.Ended() }

// Newer returns the newest change that had better go back before these, or 0. It hinders
// nothing: see repos.Changes.
func (s *Service) Newer(changes []model.Change) (int64, error) { return s.changes.Newer(changes) }

// Took returns the later change that took all these files, name → sum, from where this
// one left them, or 0.
func (s *Service) Took(change model.Change, files map[string]string) (int64, error) {
	return s.changes.Took(change.ID, files)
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
	return fmt.Errorf("%w: the album is from change %d now", ErrChanged, later)
}
