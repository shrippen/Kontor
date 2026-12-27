package library

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
)

// Spectrum tells where the sound of a file of this rate and length stops in the
// highs; all 0 when it cannot.
type Spectrum interface {
	Cutoff(ctx context.Context, file string, rate int, length time.Duration) (model.Cutoff, error)
}

// UseSpectrum lets the server look for lossless files made from lossy ones
// (Z-10). Call it before the pages are served.
func (s *Service) UseSpectrum(spectrum Spectrum) { s.spectrum = spectrum }

// MeasureCutoffs measures each lossless file that is new or changed since it
// was measured, one after the other. It only reads, and nothing leaves the
// machine. Stopped by ctx, the next run goes on from there.
func (s *Service) MeasureCutoffs(ctx context.Context) (measured int, err error) {
	if s.spectrum == nil {
		return 0, nil
	}
	if err := s.identify(); err != nil {
		return 0, err
	}
	files, err := s.albums.Uncut()
	if err != nil {
		return 0, err
	}
	for _, file := range files {
		if ctx.Err() != nil {
			return measured, ctx.Err()
		}
		if !checks.MayBeFaked(file.Codec, file.SampleRate) {
			continue
		}
		path, err := s.folders.Abs(model.Place{Root: model.RootLibrary, Rel: file.Folder + "/" + file.Name})
		if err != nil {
			return measured, err
		}
		found, err := s.spectrum.Cutoff(ctx, path, file.SampleRate, file.Length)
		switch {
		case ctx.Err() != nil:
			return measured, ctx.Err()
		case errors.Is(err, ffmpeg.ErrMissing), errors.Is(err, ffmpeg.ErrStopped):
			return measured, err
		case err != nil:
			slog.Warn("measure the highs", "folder", file.Folder, "file", file.Name, "err", err)
			continue
		}
		if err := s.albums.SetCutoff(model.AlbumFile{Folder: file.Folder, File: model.File{Name: file.Name, Size: file.Size, Changed: file.Changed}}, found); err != nil {
			return measured, err
		}
		measured++
	}
	return measured, nil
}

// fakeHints are the albums that look made from lossy files, without those the
// owner hid.
func (s *Service) fakeHints(cards []model.Card) ([]model.Hint, error) {
	cuts, err := s.albums.Cutoffs()
	if err != nil {
		return nil, err
	}
	hidden, err := s.albums.HiddenFakes()
	if err != nil {
		return nil, err
	}
	for folder := range hidden {
		delete(cuts, folder)
	}
	return checks.FakeHints(cuts, cards), nil
}

// HideFake takes an album off that list for good.
func (s *Service) HideFake(folder string) error { return s.albums.HideFake(folder) }

// HiddenFakes counts the albums taken off it.
func (s *Service) HiddenFakes() (int, error) {
	hidden, err := s.albums.HiddenFakes()
	return len(hidden), err
}

// ShowFakes brings them back.
func (s *Service) ShowFakes() error { return s.albums.ShowFakes() }
