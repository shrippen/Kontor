package library

import (
	"slices"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// The discs of an album that got its value in a run are taken back all or none
// (Z-04). Told from the changes themselves, so it holds after a restart.

// tie is the changes of the discs of one album in a run.
type tie struct {
	changes []model.Change
	stuck   []model.Change // those that cannot be taken back; told at the first
	asked   bool
}

// discTies finds, by change, the discs of a run that gave their album its
// value.
func (s *Service) discTies(stand []model.Change) (map[int64]*tie, error) {
	byFolder := map[string]model.Change{}
	for _, made := range stand {
		full, err := s.edits.changes.Get(made.ID)
		if err != nil {
			return nil, err
		}
		if setsAlbumGain(full) {
			byFolder[made.Folder] = made
		}
	}

	folders := make([]string, 0, len(byFolder))
	for folder := range byFolder {
		folders = append(folders, folder)
	}
	out := map[int64]*tie{}
	for _, group := range checks.Together(folders) {
		if len(group.Folders) < 2 {
			continue
		}
		one := &tie{}
		for _, folder := range group.Folders {
			one.changes = append(one.changes, byFolder[folder])
			out[byFolder[folder].ID] = one
		}
	}
	return out, nil
}

func setsAlbumGain(made model.Change) bool {
	return slices.ContainsFunc(made.Steps, func(step model.Step) bool {
		return step.After[model.TagAlbumGain] != nil || step.After[model.TagAlbumGainR128] != nil
	})
}

// mayBack keeps a disc as it is when another of its album cannot be taken
// back. That other one is tried all the same, and says why it cannot.
func (s *Service) mayBack(discs *tie, id int64) error {
	if discs == nil {
		return nil
	}
	if !discs.asked {
		discs.asked = true
		for _, made := range discs.changes {
			if s.edits.changes.CanUndo(made.ID) != nil {
				discs.stuck = append(discs.stuck, made)
			}
		}
	}
	if len(discs.stuck) == 0 || slices.ContainsFunc(discs.stuck, func(c model.Change) bool { return c.ID == id }) {
		return nil
	}
	return &leftOut{why: skipDisc, other: discs.stuck[0].Folder}
}
