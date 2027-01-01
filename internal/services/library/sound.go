package library

import (
	"context"
	"log/slog"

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

// checkFile reads a file and says whether it is damaged.
func (s *Service) checkFile(ctx context.Context, file model.AlbumFile) (model.Damage, error) {
	found, now, err := scan.Check(s.folders, placeOf(file))
	if err != nil {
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
	if found == model.Cut {
		return s.byEar(ctx, file)
	}
	return found, nil
}

// Checked says how many audio files were checked for damage, and of how
// many.
func (s *Service) Checked() (done, all int, err error) { return s.albums.Checked() }
