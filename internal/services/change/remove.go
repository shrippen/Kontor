package change

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// vacantRemove makes sure the folders of a removed album hold exactly the files
// the change takes, so none goes or stays unseen; for the undo, that no file is
// there.
func (s *Service) vacantRemove(change model.Change) error {
	for _, folder := range change.Removed() {
		place := model.Place{Root: model.RootLibrary, Rel: folder}
		if change.Kind == model.ChangeUndo {
			if err := s.unoccupied([]model.Place{place}); err != nil {
				return err
			}
			continue
		}

		var names []string
		for _, step := range change.Steps {
			if name, inside := strings.CutPrefix(step.From.Rel, folder+"/"); inside {
				names = append(names, name)
			}
		}
		if err := s.holdsAll(place, names); err != nil {
			return err
		}
	}
	return nil
}

// holdsAll is holds that also sees what Kontor left half written, as that would
// stay behind, and names the file that is in the way.
func (s *Service) holdsAll(folder model.Place, planned []string) error {
	names, err := scan.Every(s.folders, folder)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrChanged, folder.Rel, err)
	}
	if name := lacking(names, planned); name != "" {
		return fmt.Errorf("%w: %s is new", ErrChanged, path.Join(folder.Rel, name))
	}
	if name := lacking(planned, names); name != "" {
		return fmt.Errorf("%w: %s is gone", ErrChanged, path.Join(folder.Rel, name))
	}
	return nil
}

// leftOfRemoved makes sure removing an album left no file in its folders: one
// that came since vacantRemove looked would stay there alone.
func (s *Service) leftOfRemoved(change model.Change) error {
	if change.Kind == model.ChangeUndo {
		return nil
	}
	for _, folder := range change.Removed() {
		names, err := scan.Every(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: %s: %w", ErrChanged, folder, err)
		}
		if len(names) > 0 {
			return fmt.Errorf("%w: %s came into %s", ErrChanged, names[0], folder)
		}
	}
	return nil
}
