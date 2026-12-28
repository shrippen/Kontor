package library

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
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
	if err := s.Identify(); err != nil {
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
		case err != nil && !errors.Is(err, ffmpeg.ErrPartial):
			slog.Warn("measure the highs", "folder", file.Folder, "file", file.Name, "err", err)
			continue
		}
		if !s.stands(ctx, file, err != nil || found.Hz == 0) {
			continue // gone, changed or a disk that does not answer: another time
		}
		if err := s.albums.SetCutoff(model.AlbumFile{Folder: file.Folder, File: model.File{Name: file.Name, Size: file.Size, Changed: file.Changed}}, found); err != nil {
			return measured, err
		}
		measured++
	}
	return measured, nil
}

// stands says whether a file is still the one that was to be measured. Where
// the measure failed or told nothing, all of the file must be readable too.
func (s *Service) stands(ctx context.Context, file model.SongFile, doubtful bool) bool {
	place := model.Place{Root: model.RootLibrary, Rel: file.Folder + "/" + file.Name}
	if doubtful {
		if err := scan.ReadThrough(ctx, s.folders, place); err != nil {
			slog.Warn("measure the highs", "folder", file.Folder, "file", file.Name, "err", err)
			return false
		}
	}
	now, err := scan.Stat(s.folders, place)
	return err == nil && now.Size == file.Size && now.Changed.Equal(file.Changed)
}

// Cutoffs are the measures by folder, without those of the folders the owner
// hid.
func (s *Service) Cutoffs(among model.CutFolders) (map[string][]model.Cutoff, error) {
	found, err := s.albums.Cutoffs(checks.Sharp, among)
	if err != nil {
		return nil, err
	}
	out := map[string][]model.Cutoff{}
	for folder, m := range found {
		if !m.Hidden {
			out[folder] = m.Cuts
		}
	}
	return out, nil
}

// fakeHints are the albums that look made from lossy files.
func (s *Service) fakeHints(cards []model.Card) ([]model.Hint, error) {
	cuts, err := s.Cutoffs(model.CutSuspects)
	if err != nil {
		return nil, err
	}
	return checks.FakeHints(cuts, cards), nil
}

// HideFake takes an album off that list, for as long as its files measure as
// they do now.
func (s *Service) HideFake(folder string) error { return s.albums.HideFake(folder) }

// HiddenFakes counts the albums that would be on it but for that.
func (s *Service) HiddenFakes() (n int, err error) {
	found, err := s.albums.Cutoffs(checks.Sharp, model.CutHidden)
	if err != nil {
		return 0, err
	}
	for _, m := range found {
		if _, fake := checks.Faked(m.Cuts); fake && m.Hidden {
			n++
		}
	}
	return n, nil
}

// ShowFakes brings them back.
func (s *Service) ShowFakes() error { return s.albums.ShowFakes() }
