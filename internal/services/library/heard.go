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
	"kontor/internal/repos"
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
	// soundTries bounds a night of albums that cannot be read.
	soundTries = 3 * soundAlbums
	// unheardAgain is when a file that could not be asked about is tried anew.
	unheardAgain = 3 * 24 * time.Hour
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

// CheckTags asks about the albums that are due, up to soundAlbums a night, and
// returns how many got an answer. It only reads the files. The first failure of
// the service ends it; the next run goes on from there.
func (s *Service) CheckTags(ctx context.Context, now time.Time) (asked int, err error) {
	if s.sound.finder == nil {
		return 0, nil
	}
	if err := s.identify(); err != nil {
		return 0, err
	}
	had, tried, err := s.albums.SoundAsked(now.Add(-soundNight))
	if err != nil || had >= soundAlbums || tried >= soundTries {
		return 0, err
	}
	// The prints kept for doubles are of the first seconds only (PrintSound):
	// AcoustID needs its own, taken here.
	due := repos.Due{Answered: now.Add(-hearAgain), Failed: now.Add(-unheardAgain)}
	folders, err := s.albums.DueSound(due, soundTries-tried)
	if err != nil {
		return 0, err
	}
	for _, folder := range folders {
		if had+asked >= soundAlbums {
			break
		}
		answered, err := s.checkAlbum(ctx, folder, due, now)
		if err != nil {
			return asked, err
		}
		if answered {
			asked++
		}
	}
	return asked, nil
}

// checkAlbum asks about the due files of an album and says whether any got an
// answer.
func (s *Service) checkAlbum(ctx context.Context, folder string, due repos.Due, now time.Time) (answered bool, err error) {
	tracks, err := s.albums.UnheardTracks(folder, due)
	if err != nil {
		return false, err
	}
	for _, track := range tracks {
		one, err := s.checkTrack(ctx, track, now)
		if err != nil {
			return false, err
		}
		answered = answered || one
	}
	return answered, nil
}

// checkTrack asks about one file and says whether there is an answer. One that
// cannot be read is noted, to be tried again later.
func (s *Service) checkTrack(ctx context.Context, track model.TaggedSound, now time.Time) (bool, error) {
	place := model.Place{Root: model.RootLibrary, Rel: track.Folder + "/" + track.Name}
	path, err := s.folders.Abs(place)
	if err != nil {
		return false, err
	}
	fingerprint, length, err := s.sound.printer.Print(ctx, path)
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.Is(err, fpcalc.ErrMissing), errors.Is(err, fpcalc.ErrStopped):
		return false, err
	case err == nil && fingerprint == "":
		// fpcalc says the same of a file that cannot be decoded.
		err = scan.ReadThrough(ctx, s.folders, place)
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil {
		slog.Warn("take the fingerprint", "folder", track.Folder, "file", track.Name, "err", err)
		return false, s.albums.SetUnheard(track.AlbumFile, now)
	}

	var hits []model.SoundHit
	if fingerprint != "" {
		if hits, err = s.sound.finder.Identify(ctx, fingerprint, length); err != nil {
			return false, err
		}
	}
	// The answer is of the file as it is now, not as the catalogue has it.
	if is, err := scan.Stat(s.folders, place); err != nil || is.Size != track.Size || !is.Changed.Equal(track.Changed) {
		return false, s.albums.SetUnheard(track.AlbumFile, now)
	}
	other, off, _ := checks.OtherSound(track, hits)
	return true, s.albums.SetHeard(track.AlbumFile, other, off, now)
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
