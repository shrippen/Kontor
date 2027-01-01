package library

import (
	"context"
	"errors"
	"log/slog"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// fadedBelow is the level in dBFS under which an end has faded out.
const fadedBelow = -50.0

// Ears tells how loud the last moment of a file is, in dBFS.
type Ears interface {
	EndLevel(ctx context.Context, file string) (float64, error)
}

// UseEars lets the damage check listen to the end of an MP3 that does not say
// how long it is. Call it before the pages are served.
func (s *Service) UseEars(ears Ears) { s.ears = ears }

// byEar judges a file that is Cut. An MP3 that ends inside a frame without
// saying its length may lack a moment or much: if the sound had faded out, it
// lacks at most the moment; if it is loud or nobody can tell, it stays Cut.
func (s *Service) byEar(ctx context.Context, file model.AlbumFile) (model.Damage, error) {
	if s.ears == nil {
		return model.Cut, nil
	}
	untold, err := scan.Untold(s.folders, placeOf(file))
	if err != nil {
		return model.Cut, errLater
	}
	if !untold {
		return model.Cut, nil
	}
	path, err := s.measurable(file)
	if err != nil {
		return model.Cut, err
	}

	level, err := s.ears.EndLevel(ctx, path)
	switch {
	case ctx.Err() != nil:
		return model.Cut, ctx.Err()
	case errors.Is(err, ffmpeg.ErrStopped):
		return model.Cut, errLater // killed: that says nothing of the file
	case err != nil:
		slog.Warn("listen to the end of a file", "folder", file.Folder, "file", file.Name, "err", err)
		return model.Cut, nil
	case level < fadedBelow:
		return model.Frayed, nil
	}
	return model.Cut, nil
}
