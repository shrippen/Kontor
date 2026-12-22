package inbox

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// Genres tells the genres of an album or an artist, none when it knows none.
type Genres interface {
	Album(ctx context.Context, artist, album string) ([]string, error)
	Artist(ctx context.Context, artist string) ([]string, error)
}

// manyArtists are album artists that are no artist, in lower case.
var manyArtists = []string{"various artists", "various", "soundtrack"}

// UseGenres has every import ask for the genres of tracks without one
// (E-17). Call it before the first preview.
func (s *Service) UseGenres(genres Genres) { s.genres = genres }

// classify adds genres to the wishes of the tracks without one, as the
// owner's rules allow: one question for the album, the same answer for all.
// A failure other than a cancel is only logged: genres are not worth holding
// an album up.
func (s *Service) classify(ctx context.Context, wishes []plan.Wish, fresh freshness) error {
	if s.genres == nil {
		return nil
	}
	var lacking []int
	for i, wish := range wishes {
		if wrkit.Get(plan.Merge(wish.Track.Tags, wish.Tags), model.TagGenre) == "" {
			lacking = append(lacking, i)
		}
	}
	if len(lacking) == 0 {
		return nil
	}

	first := plan.Merge(wishes[lacking[0]].Track.Tags, wishes[lacking[0]].Tags)
	artist, album := wrkit.Get(first, model.TagAlbumArtist), wrkit.Get(first, model.TagAlbum)
	if artist == "" {
		return nil
	}

	genres, err := s.genresOf(ctx, artist, album, fresh)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		slog.Warn("importing without genres", "artist", artist, "album", album, "err", err)
		return nil
	}
	if len(genres) == 0 {
		return nil
	}
	for _, i := range lacking {
		maps.Copy(wishes[i].Tags, s.rules.Tags.Only(wishes[i].Track.Tags, model.Tags{model.TagGenre: genres}))
	}
	return nil
}

// askGenres asks for the genres of the album, else of its artist.
func (s *Service) askGenres(ctx context.Context, artist, album string) ([]string, error) {
	if album != "" {
		genres, err := s.genres.Album(ctx, artist, album)
		if err != nil || len(genres) > 0 {
			return genres, err
		}
	}
	if slices.Contains(manyArtists, strings.ToLower(artist)) {
		return nil, nil
	}
	return s.genres.Artist(ctx, artist)
}
