package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/settings"
)

const (
	// revisedFor is how long the answer for an album counts, and revisedAtOnce
	// how many albums one round asks for: a round each hour goes once through
	// 7000 albums in ten days and leaves MusicBrainz to the other parts.
	revisedFor    = 30 * 24 * time.Hour
	revisedAtOnce = 30
	// An album that fails is asked again after revisedRetry; so many failures
	// in a row end the round.
	revisedRetry  = 24 * time.Hour
	revisedGiveUp = 3
)

// Releases knows the releases of MusicBrainz as they are now.
type Releases interface {
	Release(ctx context.Context, id string) (model.Release, error)
}

// CheckRevised asks for the releases of some albums and keeps what differs
// from their files (Z-03); names is what imports write. It changes no file.
func (s *Service) CheckRevised(ctx context.Context, from Releases, names settings.ArtistLanguage, now time.Time) error {
	due, err := s.albums.DueRevised(now, revisedAtOnce)
	if err != nil {
		return err
	}
	inRow := 0
	for folder, id := range due {
		err := s.revise(ctx, from, names, folder, id, now)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			inRow = 0
			continue
		}
		if errors.Is(err, musicbrainz.ErrID) { // nobody was asked, and asking again will not help
			if err := s.albums.DelayRevised(folder, now.Add(revisedFor)); err != nil {
				return err
			}
			continue
		}
		slog.Warn("compare an album with MusicBrainz", "folder", folder, "err", err)
		if err := s.albums.DelayRevised(folder, now.Add(revisedRetry)); err != nil {
			return err
		}
		if inRow++; inRow == revisedGiveUp {
			return fmt.Errorf("compare with MusicBrainz, given up for now: %w", err)
		}
	}
	return nil
}

func (s *Service) revise(ctx context.Context, from Releases, names settings.ArtistLanguage, folder, id string, now time.Time) error {
	release, err := from.Release(ctx, id)
	if errors.Is(err, musicbrainz.ErrNotFound) {
		return s.albums.SetRevised(folder, id, []model.Revision{{Tag: model.TagReleaseID, Is: id}}, now, now.Add(revisedFor))
	}
	if err != nil {
		return err
	}
	entry, err := s.albums.Entry(folder)
	if err != nil {
		return err
	}
	return s.albums.SetRevised(folder, id, checks.RevisedNamed(entry.Tracks, release, names), now, now.Add(revisedFor))
}

// Revised lists the albums MusicBrainz differs from. What is protected (T-03) is no difference to take; a track gone is one.
func (s *Service) Revised() ([]model.Revised, error) {
	all, err := s.albums.Revised()
	if err != nil {
		return nil, err
	}
	protected, err := s.albums.KeptAll()
	if err != nil {
		return nil, err
	}
	for i, album := range all {
		kept := protected[album.Folder]
		all[i].Changes = slices.DeleteFunc(album.Changes, func(c model.Revision) bool { return c.Now != "" && isKept(kept, c.Tag) })
	}
	return slices.DeleteFunc(all, func(album model.Revised) bool { return len(album.Changes) == 0 }), nil
}

// HideRevised hides the differences of an album until they change.
func (s *Service) HideRevised(folder string) error { return s.albums.HideRevised(folder) }

// HiddenRevised counts the albums whose differences are hidden.
func (s *Service) HiddenRevised() (int, error) { return s.albums.HiddenRevised() }

// ShowRevised brings all hidden differences back.
func (s *Service) ShowRevised() error { return s.albums.ShowRevised() }

// AskedRevised counts the albums that were compared, and all that can be.
func (s *Service) AskedRevised() (done, all int, err error) { return s.albums.AskedRevised() }
