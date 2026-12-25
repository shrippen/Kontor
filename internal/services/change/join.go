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

// vacantJoin makes sure the folder an import joins is there, holds the
// audio files the preview saw, no more and no fewer (a track may have come
// that the import would add again), and has no file where a new one goes,
// in any spelling.
func (s *Service) vacantJoin(change model.Change) error {
	place := model.Place{Root: model.RootLibrary, Rel: change.Folder}
	found, err := scan.Here(s.folders, place)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is gone", ErrChanged, change.Folder)
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrChanged, change.Folder, err)
	}
	audio := make([]string, 0, len(found.Tracks))
	for _, track := range found.Tracks {
		audio = append(audio, path.Base(track.Place.Rel))
	}
	if !slices.Equal(slices.Sorted(slices.Values(audio)), slices.Sorted(slices.Values(change.Joins))) {
		return fmt.Errorf("%w: the audio files of %s differ from the preview", ErrChanged, change.Folder)
	}

	names, err := scan.Names(s.folders, place)
	if err != nil {
		return err
	}
	for _, step := range change.Steps {
		target := strings.TrimPrefix(step.To.Rel, change.Folder+"/")
		if i := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(name, target) }); i >= 0 {
			return fmt.Errorf("%w: %s holds %s already", ErrChanged, change.Folder, names[i])
		}
	}
	return nil
}
