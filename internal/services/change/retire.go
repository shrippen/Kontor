package change

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// vacantRetire makes sure an entry of backup holds exactly the files the change
// takes, so none stays behind unseen; for the undo, that no file is there.
func (s *Service) vacantRetire(change model.Change) error {
	entry := strings.TrimPrefix(change.Folder, model.Place{Root: model.RootBackup}.String())
	place := model.Place{Root: model.RootBackup, Rel: entry}
	if change.Kind == model.ChangeUndo {
		return s.unoccupied([]model.Place{place})
	}

	// Every, not Names: it refuses a link, also as the folder itself.
	names, err := scan.Every(s.folders, place)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is gone", ErrChanged, place)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", place, err)
	}
	planned := make([]string, 0, len(change.Steps))
	for _, step := range change.Steps {
		// A loose file is "." below itself.
		name := "."
		if step.From.Rel != entry {
			name = strings.TrimPrefix(step.From.Rel, path.Clean(entry)+"/")
		}
		planned = append(planned, name)
	}
	slices.Sort(names)
	slices.Sort(planned)
	if !slices.Equal(names, planned) {
		return fmt.Errorf("%w: the files of %s differ from the preview", ErrChanged, place)
	}
	return nil
}
