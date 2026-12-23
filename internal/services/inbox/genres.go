package inbox

import (
	"context"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// Genres tells the genres of an album or an artist, none when it knows none.
type Genres interface {
	Album(ctx context.Context, artist, album string) ([]string, error)
	Artist(ctx context.Context, artist string) ([]string, error)
}

// soundtrack is MusicBrainz' type of a soundtrack, and what some name its
// album artist.
const soundtrack = "soundtrack"

// manyArtists are album artists that are no artist, in lower case.
var manyArtists = []string{"various artists", "various", soundtrack}

// oneGenre are the formats that get a single genre: TagLib reads several
// back in another order, and the import would be refused.
var oneGenre = []string{".wma"}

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
		if wrkit.Get(plan.Merge(wish.Track.Tags, wish.Tags), model.TagGenre) == "" && s.mayFill(wish) {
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

	ask := genreQuestion{Artist: artist, Album: album}
	if !collective(first) {
		ask.Else = artist
	}
	genres, err := s.genresOf(ctx, ask, fresh)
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
		found := genres
		if slices.Contains(oneGenre, strings.ToLower(path.Ext(wishes[i].Track.Place.Rel))) {
			found = genres[:1]
		}
		maps.Copy(wishes[i].Tags, s.rules.Tags.Only(wishes[i].Track.Tags, model.Tags{model.TagGenre: found}))
	}
	return nil
}

// mayFill says whether the owner's rules let a genre into the file.
func (s *Service) mayFill(wish plan.Wish) bool {
	return len(s.rules.Tags.Only(wish.Track.Tags, model.Tags{model.TagGenre: {"any"}})[model.TagGenre]) > 0
}

// collective says whether the album artist's own genres say nothing of the
// album: a compilation or a soundtrack, told as the path rules do.
func collective(tags model.Tags) bool {
	return paths.Various(tags) || slices.Contains(manyArtists, strings.ToLower(wrkit.Get(tags, model.TagAlbumArtist))) ||
		slices.ContainsFunc(wrkit.Values(tags, model.TagReleaseType), func(kind string) bool { return strings.Contains(strings.ToLower(kind), soundtrack) })
}

// genreQuestion asks for the genres of an album, else for those of the
// artist Else, "" for none.
type genreQuestion struct{ Artist, Album, Else string }

func (s *Service) askGenres(ctx context.Context, ask genreQuestion) ([]string, error) {
	if ask.Album != "" {
		genres, err := s.genres.Album(ctx, ask.Artist, ask.Album)
		if err != nil || len(genres) > 0 {
			return genres, err
		}
	}
	if ask.Else == "" {
		return nil, nil
	}
	return s.genres.Artist(ctx, ask.Else)
}
