package prepare

import (
	"reflect"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/settings"
)

func genreRuled(t *testing.T) *Planner {
	t.Helper()
	tags, err := plan.NewTagRules(settings.Tags{Genres: settings.Genres{
		Map: map[string]settings.GenreList{"Pop Rock": {"Rock"}}, Drop: []string{"live"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return &Planner{rules: Rules{Tags: tags}}
}

// A release that names only a genre left out does not clear that of the file,
// and a protected genre is written as the album has it.
func TestWantedGenres(t *testing.T) {
	p := genreRuled(t)
	track := model.Track{Tags: model.Tags{"GENRE": {"Jazz"}}}
	if got := p.wanted(track, model.Tags{"GENRE": {"live"}}, terms{releaseID: firstID}); len(got) != 0 {
		t.Errorf("the genre of the file: %v", got)
	}

	own := model.Tags{"GENRES": {"Pop Rock", "live"}}
	kept := protected{applies: true, tags: []string{"GENRES"}, tracks: []model.Track{{Tags: own}}}
	if got := p.wanted(track, model.Tags{"GENRES": {"Folk"}}, terms{releaseID: firstID, kept: kept}); !reflect.DeepEqual(got, own) {
		t.Errorf("protected: %v", got)
	}
}

// Editions that differ only in genres the rules merge are written the same.
func TestAlikeGenres(t *testing.T) {
	release := func(genre string) model.Release {
		return model.Release{Tracks: []model.ReleaseTrack{{Tags: model.Tags{"TITLE": {"One"}, "TRACKNUMBER": {"1"}, "GENRE": {genre}}}}}
	}
	tracks := []model.Track{{Tags: model.Tags{"TITLE": {"One"}, "TRACKNUMBER": {"1"}}}}
	if p := genreRuled(t); !p.alike(tracks, release("Rock"), release("pop-rock")) || p.alike(tracks, release("Rock"), release("Folk")) {
		t.Error("told by the genres before the rules")
	}
}
