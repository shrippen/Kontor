package library

import (
	"context"
	"errors"
	"log/slog"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// The measures of the sound, night by night:
//
//	due files ─► measure ─► still the same file? ─► keep
//
// What is taken of a file that changed meanwhile would not be of the one in
// the catalogue.

// errLater leaves a file for another run.
var errLater = errors.New("another time")

// measureEach measures one file after the other and returns of how many the
// result was kept. measure returns errLater for a file to leave; any other
// error of it or of keep ends the run, as does ctx.
func measureEach[F, R any](ctx context.Context, s *Service, due []F, fileOf func(F) model.AlbumFile,
	measure func(F) (R, error), keep func(model.AlbumFile, R) error) (kept int, err error) {
	for _, one := range due {
		if ctx.Err() != nil {
			return kept, ctx.Err()
		}
		found, err := measure(one)
		if errors.Is(err, errLater) {
			continue
		}
		if err != nil {
			return kept, err
		}
		file := fileOf(one)
		if !s.unchanged(file) {
			continue // gone or changed: another time
		}
		if err := keep(file, found); err != nil {
			return kept, err
		}
		kept++
	}
	return kept, nil
}

// measurable is the path of a file for a program that measures it. A link out
// of the library is left, so that it does not hold up the files after it.
func (s *Service) measurable(file model.AlbumFile) (string, error) {
	path, err := s.folders.Abs(placeOf(file))
	if errors.Is(err, files.ErrOutside) {
		slog.Warn("measure a file", "folder", file.Folder, "file", file.Name, "err", err)
		return "", errLater
	}
	return path, err
}

// unchanged says whether a file is still the one the catalogue has.
func (s *Service) unchanged(file model.AlbumFile) bool {
	now, err := scan.Stat(s.folders, placeOf(file))
	return err == nil && now.Size == file.Size && now.Changed.Equal(file.Changed)
}

// placeOf is where a file of the catalogue lies.
func placeOf(file model.AlbumFile) model.Place {
	return model.Place{Root: model.RootLibrary, Rel: file.Folder + "/" + file.Name}
}

// asListed is the file of a list that holds just that.
func asListed(file model.AlbumFile) model.AlbumFile { return file }
