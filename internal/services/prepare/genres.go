package prepare

import (
	"context"
	"log/slog"
	"maps"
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

// classify adds genres to the wishes of the tracks without one, as the
// owner's rules allow: one question for the album, the same answer for all.
// A failure other than a cancel is a *genresError: genres are not worth
// holding an album up, the preview only says that they are missing.
func (p *Planner) classify(ctx context.Context, wishes []plan.Wish, fresh Freshness) error {
	if p.genres == nil {
		return nil
	}
	var lacking []int
	for i, wish := range wishes {
		if p.lacksGenre(wish) {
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
	genres, err := p.genresOf(ctx, ask, fresh)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		slog.Warn("importing without genres", "artist", artist, "album", album, "err", err)
		return &genresError{err}
	}
	// Before one is picked for a format that takes only one.
	genres = p.rules.Tags.Genres(genres)
	if len(genres) == 0 {
		return nil
	}
	for _, i := range lacking {
		found := genres
		if plan.OneGenre(wishes[i].Track.Named()) {
			found = genres[:1]
		}
		maps.Copy(wishes[i].Tags, p.rules.Tags.Only(wishes[i].Track.Tags, model.Tags{model.TagGenre: found}))
	}
	return nil
}

// genresError is a failed question for genres.
type genresError struct{ err error }

func (e *genresError) Error() string { return e.err.Error() }

func (e *genresError) Unwrap() error { return e.err }

// lacksGenre says whether a track ends up without a genre it could have.
func (p *Planner) lacksGenre(wish plan.Wish) bool {
	return wrkit.Get(plan.Merge(wish.Track.Tags, wish.Tags), model.TagGenre) == "" && p.mayFill(wish)
}

// missed keeps why asking failed only if a track that comes lacks a genre:
// all of the folder were asked for, an album joined takes but some.
func (p *Planner) missed(why string, wishes []plan.Wish) string {
	if !slices.ContainsFunc(wishes, p.lacksGenre) {
		return ""
	}
	return why
}

// mayFill says whether the owner's rules let a genre into the file.
func (p *Planner) mayFill(wish plan.Wish) bool {
	return len(p.rules.Tags.Only(wish.Track.Tags, model.Tags{model.TagGenre: {"any"}})[model.TagGenre]) > 0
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

func (p *Planner) askGenres(ctx context.Context, ask genreQuestion) ([]string, error) {
	if ask.Album != "" {
		genres, err := p.genres.Album(ctx, ask.Artist, ask.Album)
		if err != nil || len(genres) > 0 {
			return genres, err
		}
	}
	if ask.Else == "" {
		return nil, nil
	}
	return p.genres.Artist(ctx, ask.Else)
}
