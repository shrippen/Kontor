package library

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/fpcalc"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// Checking tags against the sound (#290):
//
//	due albums ─► fpcalc ─► AcoustID ─► checks.OtherSound ─► heard ─► hint
//
// The hint leads to the comparison with MusicBrainz; nothing is written here.

const (
	// soundAlbums is how many albums a night asks about: at a request a second
	// about half an hour, and a collection of 18000 albums in half a year.
	soundAlbums = 100
	// soundNight is the span soundAlbums counts in, so that a restart in the
	// quiet hours asks no more.
	soundNight = 20 * time.Hour
	// hearAgain is when a file that did not change is asked about anew:
	// AcoustID learns.
	hearAgain = 182 * 24 * time.Hour
)

// Fingerprinter takes the fingerprint AcoustID knows of a whole file and tells
// how long it plays; "" for one that cannot be decoded.
type Fingerprinter interface {
	Print(ctx context.Context, file string) (string, time.Duration, error)
}

// Identifier tells which recordings a fingerprint is.
type Identifier interface {
	Identify(ctx context.Context, fingerprint string, length time.Duration) ([]model.SoundHit, error)
}

// sound is what tags are checked with; without finder it is off.
type sound struct {
	printer Fingerprinter
	finder  Identifier
}

// UseSound has the tags checked against the sound: fingerprint and length of
// files leave the machine. Call it before the pages are served.
func (s *Service) UseSound(printer Fingerprinter, finder Identifier) {
	s.sound = sound{printer: printer, finder: finder}
}

// CheckTags asks about the albums that are due, up to soundAlbums a night. It
// only reads the files. The first failure of the service ends it; the next run
// goes on from there.
func (s *Service) CheckTags(ctx context.Context, now time.Time) (asked int, err error) {
	if s.sound.finder == nil {
		return 0, nil
	}
	if err := s.identify(); err != nil {
		return 0, err
	}
	had, err := s.albums.SoundAsked(now.Add(-soundNight))
	if err != nil || had >= soundAlbums {
		return 0, err
	}
	// The prints kept for doubles are of the first seconds only (PrintSound):
	// AcoustID needs its own, taken here.
	before := now.Add(-hearAgain)
	folders, err := s.albums.DueSound(before, soundAlbums-had)
	if err != nil {
		return 0, err
	}
	for _, folder := range folders {
		tracks, err := s.albums.UnheardTracks(folder, before)
		if err != nil {
			return asked, err
		}
		for _, track := range tracks {
			if err := s.checkTrack(ctx, track, now); err != nil {
				return asked, err
			}
		}
		asked++
	}
	return asked, nil
}

// checkTrack asks about one file. One that cannot be read is left for another
// time.
func (s *Service) checkTrack(ctx context.Context, track model.TaggedSound, now time.Time) error {
	place := model.Place{Root: model.RootLibrary, Rel: track.Folder + "/" + track.Name}
	path, err := s.folders.Abs(place)
	if err != nil {
		return err
	}
	fingerprint, length, err := s.sound.printer.Print(ctx, path)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, fpcalc.ErrMissing), errors.Is(err, fpcalc.ErrStopped):
		return err
	case err != nil:
		slog.Warn("take the fingerprint", "folder", track.Folder, "file", track.Name, "err", err)
		return nil
	}

	var hits []model.SoundHit
	if fingerprint != "" {
		if hits, err = s.sound.finder.Identify(ctx, fingerprint, length); err != nil {
			return err
		}
	}
	// The answer is of the file as it is now, not as the catalogue has it.
	if is, err := scan.Stat(s.folders, place); err != nil || is.Size != track.Size || !is.Changed.Equal(track.Changed) {
		return nil
	}
	other, off, _ := checks.OtherSound(track, hits)
	return s.albums.SetHeard(track.AlbumFile, other, off, now)
}

// soundHints are the albums heard as something else; none while switched off.
func (s *Service) soundHints(cards []model.Card) ([]model.Hint, error) {
	if s.sound.finder == nil {
		return nil, nil
	}
	heard, _, err := s.albums.Misheard()
	if err != nil {
		return nil, err
	}
	return checks.SoundHints(heard, cards), nil
}

// HideHeard takes an album off that list, while the same is heard in it.
func (s *Service) HideHeard(folder string) error { return s.albums.HideHeard(folder) }

// HiddenHeard counts the albums that would be on it but for that.
func (s *Service) HiddenHeard() (int, error) {
	if s.sound.finder == nil {
		return 0, nil
	}
	_, hidden, err := s.albums.Misheard()
	return hidden, err
}

// ShowHeard brings them back.
func (s *Service) ShowHeard() error { return s.albums.ShowHeard() }
