package change

import (
	"errors"
	"fmt"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// What must hold before a change may run: it is of this library, and no
// earlier change that is not over stands in its way.

// own refuses a change of another library: the same steps would alter other
// files here.
func (s *Service) own(change model.Change) error {
	if change.Library != s.changes.Library() {
		return fmt.Errorf("change %d: %w", change.ID, errForeign)
	}
	return nil
}

// free makes sure no interrupted or stuck change is left for the folder.
func (s *Service) free(folder string) error {
	busy, state, err := s.changes.FolderBusy(folder)
	if err != nil {
		return err
	}
	return unfinished(busy, state, "the next change")
}

// unfinished is the error for an open change that is in the way, nil for 0;
// next is what tries to end it.
func unfinished(busy int64, state model.ChangeState, next string) error {
	switch {
	case busy == 0:
		return nil
	case state == model.StateStuck:
		return fmt.Errorf("%w; see change %d in the history, or \"kontor show %d\", then \"kontor retry %d\"", ErrUnfinished, busy, busy, busy)
	default:
		return fmt.Errorf("%w; see change %d in the history, or \"kontor show %d\"; %s tries again", ErrUnfinished, busy, busy, next)
	}
}

// freeAll is free for the folder a change writes and the one it replaces,
// and for the inbox folders it shares with another library.
func (s *Service) freeAll(change model.Change) error {
	for _, folder := range []string{change.Folder, change.Replaces} {
		if folder == "" {
			continue
		}
		if err := s.free(folder); err != nil {
			return err
		}
		if !change.Moves() {
			continue
		}
		// A book in this one goes along: a retry would look for it here.
		inner, state, err := s.changes.BelowBusy(folder)
		if err := errors.Join(err, unfinished(inner, state, "the next change")); err != nil {
			return err
		}
	}

	// The other discs of a removed album.
	if change.Removes() {
		for _, folder := range change.Removed() {
			if err := s.free(folder); err != nil {
				return err
			}
		}
	}

	busy, state, err := s.changes.InboxBusy(change)
	if err != nil {
		return err
	}
	return unfinished(busy, state, "the next change of its library or the next start")
}

// freeTrash gives the change folders of the trash that are not there yet. A
// trash that cannot be asked keeps the names: the checks say what is wrong, in
// their own order.
func (s *Service) freeTrash(change model.Change) model.Change {
	return plan.FreeTrash(change, func(place model.Place) bool {
		taken, err := scan.Exists(s.folders, place)
		return err == nil && taken
	})
}
