package library_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// The comparison with MusicBrainz does not offer what the genre rules merge or
// leave out, nor to clear the genre.
func TestCompareGenreRules(t *testing.T) {
	for _, genre := range []string{"pop rock", "live"} {
		release := fogEntry()
		for _, track := range release.Tracks {
			track.Tags["GENRE"] = []string{genre}
		}
		w, _ := comparing(t, release, settings.Tags{Genres: settings.Genres{
			Map: map[string]settings.GenreList{"Pop Rock": {"Pop"}}, Drop: []string{"live"},
		}})
		for _, field := range w.compared(t, fogID).Fields {
			if field.Tag == model.TagGenre && field.Differ {
				t.Errorf("%s: offered %+v", genre, field)
			}
		}
	}
}
