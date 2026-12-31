package change

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// check makes sure no step has been done and no file was touched.
func (s *Service) check(change model.Change) error {
	if err := s.vacant(change); err != nil {
		return err
	}

	// A step may put a file where an earlier step of the change takes one
	// away: a new file in the place of the old one, or the old one back.
	// Or copy the file an earlier step puts in the trash (an edit).
	emptied, landed := map[model.Place]bool{}, map[model.Place]string{}
	for _, step := range change.Steps {
		if sum, ok := landed[step.From]; ok && sum == step.FromSum && emptied[step.To] {
			continue
		}
		bare, err := s.noTrashFor(step)
		if err != nil {
			return err
		}
		if err := s.untouched(step, emptied[step.To] || bare); err != nil {
			return err
		}
		if step.Kind == model.StepMove {
			emptied[step.From], landed[step.To] = true, step.FromSum
		}
	}
	return nil
}

// noTrashFor says whether a step goes to a trash that is not made yet, as on a
// new install that only reads: the lock makes it before anything is written.
func (s *Service) noTrashFor(step model.Step) (bool, error) {
	if step.To.Root != model.RootTrash {
		return false, nil
	}
	there, err := files.Exists(s.folders[model.RootTrash])
	return !there, err
}

// untouched makes sure a step has not been done. Its source alone is checked
// (sourceOnly) where the target tells nothing: another step of the change
// takes the file there away, or there is no trash yet.
func (s *Service) untouched(step model.Step, sourceOnly bool) error {
	if !sourceOnly {
		status, err := s.writer.Status(step)
		if err != nil {
			return err
		}
		if status == apply.Before {
			return nil
		}
		if step.From.Root == model.RootTrash && (step.To.Root == model.RootInbox || step.To.Root == model.RootBackup) {
			return s.unrestorable(step)
		}
		return fmt.Errorf("%w: %s to %s", ErrChanged, step.From, step.To)
	}

	// A written file has no source.
	if step.Kind == model.StepWrite {
		return nil
	}
	sum, err := s.writer.Sum(step.From)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && sum != step.FromSum) {
		if step.From.Root == model.RootTrash {
			return fmt.Errorf("%w: %w: %s", ErrChanged, ErrNoOriginal, step.From)
		}
		return fmt.Errorf("%w: %s to %s", ErrChanged, step.From, step.To)
	}
	return err
}

// unrestorable says why an original cannot come back from the trash.
func (s *Service) unrestorable(step model.Step) error {
	sum, err := s.writer.Sum(step.From)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && sum != step.FromSum) {
		return fmt.Errorf("%w: %w: %s", ErrChanged, ErrNoOriginal, step.From)
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: %w: %s", ErrChanged, ErrBlocked, step.To)
}

// vacant makes sure the folder an import or a shelve creates holds no file,
// the folder an import joins is as the preview saw it, and the folder an
// import replaces, or a book comes from, holds exactly the files it takes.
func (s *Service) vacant(change model.Change) error {
	if change.Retires() {
		return s.vacantRetire(change)
	}
	if change.Removes() {
		return s.vacantRemove(change)
	}
	switch change.Kind {
	case model.ChangeImport:
		// A book takes its whole folder: a part that came since would be
		// missing in it. An album of the music leaves what it does not take.
		if s.changes.Library() != model.MusicLibrary {
			folder, names := plan.Drained(change)
			if err := s.holds(model.Place{Root: model.RootInbox, Rel: folder}, names); err != nil {
				return err
			}
		}
		return s.vacantImport(change)
	case model.ChangeMove:
		return s.vacantMove(change)
	case model.ChangeShelve, model.ChangeUndo:
		if change.Moves() {
			return s.vacantMove(change)
		}
		if change.Kind == model.ChangeUndo && change.Replaces != "" {
			return s.vacantUndo(change)
		}
		return s.unoccupied(plan.Landings(change))
	}
	return nil
}

// unoccupied makes sure no file is in any of the folders.
func (s *Service) unoccupied(places []model.Place) error {
	for _, place := range places {
		taken, err := scan.Taken(s.folders, place)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: %s", ErrOccupied, place)
		}
	}
	return nil
}

func (s *Service) vacantImport(change model.Change) error {
	if len(change.Joins) > 0 {
		return s.vacantJoin(change)
	}
	taken, err := scan.Taken(s.folders, model.Place{Root: model.RootLibrary, Rel: change.Folder})
	if err != nil {
		return err
	}
	if taken && change.Folder != change.Replaces {
		return &TakenError{Folder: change.Folder}
	}
	if change.Replaces == "" {
		return nil
	}

	return s.sameFiles(change)
}

// sameFiles makes sure the folder a replacement or its undo moves files
// out of holds exactly those files: a file that came since would be put in
// the trash unseen.
func (s *Service) sameFiles(change model.Change) error {
	return s.holds(model.Place{Root: model.RootLibrary, Rel: change.Replaces}, plan.Vacated(change))
}

// holds makes sure a folder has these files, no more and no fewer.
func (s *Service) holds(folder model.Place, planned []string) error {
	names, err := scan.Names(s.folders, folder)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is gone", ErrChanged, folder.Rel)
	}
	if err != nil {
		return err
	}
	if !slices.Equal(slices.Sorted(slices.Values(names)), slices.Sorted(slices.Values(planned))) {
		return fmt.Errorf("%w: the files of %s differ from the preview", ErrChanged, folder.Rel)
	}
	return nil
}

// vacantUndo makes sure an undo of a replacement finds the old folder as
// the replacement left it: the new album alone where both share a folder,
// else nothing at all.
func (s *Service) vacantUndo(change model.Change) error {
	if change.Replaces == change.Folder {
		return s.sameFiles(change)
	}
	place := model.Place{Root: model.RootLibrary, Rel: change.Replaces}
	taken, err := scan.Taken(s.folders, place)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%w: %s", ErrOccupied, place)
	}
	return nil
}
