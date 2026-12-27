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

// ErrOneFolder means the disk takes the old and the new name for one folder,
// as it does not tell "fog" from "Fog", or one is a link to the other.
var ErrOneFolder = errors.New("on this disk both names are the same folder")

// vacantMove makes sure a book, or the undo that brings it back, takes all
// that is in the folder it leaves, and lands where no file is. A link in
// either refuses it: moved, it could lead nowhere.
//
// A folder there without any file in it, at whatever depth, is no obstacle.
func (s *Service) vacantMove(change model.Change) error {
	from, to := change.Route()
	// Only names of files change: each step checks its own.
	if from == to {
		return nil
	}
	old, dest := model.Place{Root: model.RootLibrary, Rel: from}, model.Place{Root: model.RootLibrary, Rel: to}

	there, err := scan.Every(s.folders, old)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is gone", ErrChanged, from)
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrChanged, from, err)
	}
	var planned []string
	for _, step := range change.Steps {
		// A move of the music may take a file from beside the folder too.
		if name, inside := strings.CutPrefix(step.From.Rel, from+"/"); inside {
			planned = append(planned, name)
		}
	}
	if name := lacking(there, planned); name != "" {
		return fmt.Errorf("%w: %s is new", ErrChanged, path.Join(from, name))
	}
	if name := lacking(planned, there); name != "" {
		return fmt.Errorf("%w: %s is gone", ErrChanged, path.Join(from, name))
	}

	// An undo goes back into a folder this found to be another one.
	if change.Kind != model.ChangeUndo {
		one, err := scan.Within(s.folders, old, dest)
		if err != nil {
			return err
		}
		if one {
			return fmt.Errorf("%w: %s, %s", ErrOneFolder, from, to)
		}
	}
	return s.bare(dest, old)
}

// leftNone makes sure a move left no file in the old folder: one that came
// since vacantMove looked, while Kontor read or moved the others, would stay
// there alone.
func (s *Service) leftNone(change model.Change) error {
	if change.Retires() {
		return s.leftOfEntry(change)
	}
	if change.Removes() {
		return s.leftOfRemoved(change)
	}
	if !change.Moves() {
		return nil
	}
	from, to := change.Route()
	if from == to {
		return nil
	}
	names, err := scan.Every(s.folders, model.Place{Root: model.RootLibrary, Rel: from})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrChanged, from, err)
	}
	var landed []string // the new folder may lie in the old one, at an undo
	for _, step := range change.Steps {
		landed = append(landed, strings.TrimPrefix(step.To.Rel, from+"/"))
	}
	if name := lacking(names, landed); name != "" {
		return fmt.Errorf("%w: %s is new", ErrChanged, path.Join(from, name))
	}
	return nil
}

// bare makes sure no file lies in a folder, but for those in the folder a book
// leaves, which may lie in it.
func (s *Service) bare(folder, leaving model.Place) error {
	there, err := scan.Every(s.folders, folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrOccupied, folder, err)
	}
	for _, name := range there {
		file := path.Join(folder.Rel, name)
		if !strings.HasPrefix(file, leaving.Rel+"/") {
			return fmt.Errorf("%w: %s", ErrOccupied, file)
		}
	}
	return nil
}

// way makes sure no file or link stands where the folder a book or its text goes back to
// would be, or one above it: through a link it could land anywhere.
func (s *Service) way(change model.Change) error {
	if !change.Kind.ByFiles() {
		return nil
	}
	to := change.Folder
	if change.Moves() {
		to = change.Replaces
	}
	name, err := scan.Obstacle(s.folders, model.Place{Root: model.RootLibrary, Rel: to})
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrOccupied, name, err)
	}
	if name != "" {
		return fmt.Errorf("%w: %s", ErrOccupied, name)
	}
	return nil
}

// lacking returns a name of the first list that the second lacks, or "".
func lacking(names, in []string) string {
	known := map[string]bool{}
	for _, name := range in {
		known[name] = true
	}
	if i := slices.IndexFunc(names, func(name string) bool { return !known[name] }); i >= 0 {
		return names[i]
	}
	return ""
}
