package library

import (
	"context"
	"errors"
	"log/slog"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// CheckSound reads the audio files that are new or changed since they were
// checked, one after the other, and keeps which are damaged (Z-02). It only
// reads. Stopped by ctx, the next run goes on from there. A file that is not
// the one the last scan saw waits for the next run; one that cannot be read
// is kept as damaged and tried again then.
func (s *Service) CheckSound(ctx context.Context) (checked, damaged int, err error) {
	if err := s.Identify(); err != nil {
		return 0, 0, err
	}
	files, err := s.albums.Unchecked(ctx)
	if err != nil {
		return 0, 0, err
	}
	checked, err = measureEach(ctx, s, files, asListed,
		func(file model.AlbumFile) (model.Damage, error) { return s.checkFile(ctx, file) },
		func(file model.AlbumFile, found model.Damage) error {
			if err := s.albums.SetChecked(file, found); err != nil {
				return err
			}
			if found != model.Whole && found != model.Frayed {
				damaged++
			}
			return nil
		})
	return checked, damaged, err
}

// UseEars lets the damage check listen to the end of an MP3 that does not say
// how long it is. Call it before the pages are served.
func (s *Service) UseEars(ears scan.Ears) { s.ears = ears }

// checkFile reads a file and says whether it is damaged.
func (s *Service) checkFile(ctx context.Context, file model.AlbumFile) (model.Damage, error) {
	found, now, err := scan.CheckByEar(ctx, s.folders, placeOf(file), s.ears)
	switch {
	case err != nil && ctx.Err() != nil:
		return found, ctx.Err()
	case errors.Is(err, ffmpeg.ErrStopped):
		return found, errLater // killed: that says nothing of the file
	case errors.Is(err, scan.ErrUnheard):
		slog.Warn("listen to the end of a file", "folder", file.Folder, "file", file.Name, "err", err)
		err = nil // it stays as it was found
	case err != nil:
		slog.Warn("check a file for damage", "folder", file.Folder, "file", file.Name, "err", err)
	}
	if err != nil && found != model.Unread {
		return found, errLater
	}
	// Changed since the last scan, or a link the catalogue does not follow (over
	// another link, out of the library): the next run reads it.
	if now.Size != file.Size || !now.Changed.Equal(file.Changed) {
		return found, errLater
	}
	return found, nil
}

// Checked says how many audio files were checked for damage, and of how
// many.
func (s *Service) Checked() (done, all int, err error) { return s.albums.Checked() }
