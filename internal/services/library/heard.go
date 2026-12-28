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
	// soundFails is how many failures of the service in a row end a night: it
	// is down, not one file odd to it.
	soundFails = 3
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
// returns how many got an answer. It only reads the files. A refused key or
// soundFails failures of the service in a row end it; the next run goes on from
// there.
func (s *Service) CheckTags(ctx context.Context, now time.Time) (asked int, err error) {
	if s.sound.finder == nil {
		return 0, nil
	}
	if err := s.Identify(); err != nil {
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
	night := &night{due: due, now: now}
	for _, folder := range folders {
		if had+asked >= soundAlbums {
			break
		}
		answered, err := s.checkAlbum(ctx, folder, night)
		if err != nil {
			return asked, err
		}
		if answered {
			asked++
		}
	}
	return asked, nil
}

// night is one run of CheckTags.
type night struct {
	due   repos.Due
	now   time.Time
	fails int // of the service, in a row
}

// checkAlbum asks about the due files of an album and says whether any got an
// answer.
func (s *Service) checkAlbum(ctx context.Context, folder string, night *night) (answered bool, err error) {
	tracks, err := s.albums.UnheardTracks(folder, night.due)
	if err != nil {
		return false, err
	}
	for _, track := range tracks {
		one, err := s.checkTrack(ctx, track, night)
		if err != nil {
			return false, err
		}
		answered = answered || one
	}
	return answered, nil
}

// checkTrack asks about one file and says whether there is an answer. One that
// cannot be asked about is noted, to be tried again later.
func (s *Service) checkTrack(ctx context.Context, track model.TaggedSound, night *night) (bool, error) {
	place := model.Place{Root: model.RootLibrary, Rel: track.Folder + "/" + track.Name}
	path, err := s.folders.Abs(place)
	if err != nil {
		return false, s.skip(track, night, err) // a link out of the library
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
		return false, s.skip(track, night, err)
	}

	var hits []model.SoundHit
	if fingerprint != "" {
		if hits, err = s.sound.finder.Identify(ctx, fingerprint, length); err != nil {
			return false, s.unanswered(ctx, track, night, err)
		}
		night.fails = 0
	}
	// The answer is of the file as it is now, not as the catalogue has it.
	if is, err := scan.Stat(s.folders, place); err != nil || is.Size != track.Size || !is.Changed.Equal(track.Changed) {
		return false, s.albums.SetUnheard(track.AlbumFile, night.now)
	}
	other, off, _ := checks.OtherSound(track, hits)
	return true, s.albums.SetHeard(track.AlbumFile, other, off, night.now)
}

// skip notes a file that cannot be asked about.
func (s *Service) skip(track model.TaggedSound, night *night, why error) error {
	slog.Warn("check the tags against the sound", "folder", track.Folder, "file", track.Name, "err", why)
	return s.albums.SetUnheard(track.AlbumFile, night.now)
}

// unanswered handles a failure of the service for a file. A refused key or the
// end of the run notes nothing; else the file is noted, and the failure is
// returned once it was one of soundFails in a row.
func (s *Service) unanswered(ctx context.Context, track model.TaggedSound, night *night, why error) error {
	if ctx.Err() != nil || errors.Is(why, model.ErrKeyRefused) {
		return why
	}
	if err := s.skip(track, night, why); err != nil {
		return err
	}
	if night.fails++; night.fails < soundFails {
		return nil
	}
	return why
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
