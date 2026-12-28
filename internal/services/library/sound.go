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
	files, err := s.albums.Unchecked()
	if err != nil {
		return 0, 0, err
	}
	for _, file := range files {
		if ctx.Err() != nil {
			return checked, damaged, ctx.Err()
		}
		found, now, err := scan.Check(s.folders, model.Place{Root: model.RootLibrary, Rel: file.Folder + "/" + file.Name})
		if err != nil {
			slog.Warn("check a file for damage", "folder", file.Folder, "file", file.Name, "err", err)
		}
		if err != nil && found != model.Unread {
			continue
		}
		if now.Size != file.Size || !now.Changed.Equal(file.Changed) {
			continue
		}
		if err := s.albums.SetChecked(file, found); err != nil {
			return checked, damaged, err
		}
		checked++
		if found != model.Whole {
			damaged++
		}
	}
	return checked, damaged, nil
}

// Checked says how many audio files were checked for damage, and of how
// many.
func (s *Service) Checked() (done, all int, err error) { return s.albums.Checked() }
