package prepare

import (
	"context"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
)

type twoGenres struct{}

func (twoGenres) Album(context.Context, string, string) ([]string, error) {
	return []string{"Rock", "Folk"}, nil
}

func (twoGenres) Artist(context.Context, string) ([]string, error) { return nil, nil }

// How many genres a file takes goes by what it is, not by its wrong name (#288).
func TestGenresOfMisnamed(t *testing.T) {
	for _, c := range []struct {
		name string
		is   model.FileFormat
		want int
	}{{"1.flac", model.FormatWMA, 1}, {"1.wma", model.FormatFLAC, 2}} {
		p := genreRuled(t)
		p.UseGenres(twoGenres{})
		track := model.Track{Place: model.Place{Root: model.RootInbox, Rel: "a/" + c.name}, Actual: c.is,
			Tags: model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"Fog"}}}
		wishes := []plan.Wish{{Track: track, Tags: model.Tags{}}}
		if err := p.classify(context.Background(), wishes, 0); err != nil {
			t.Fatal(err)
		}
		if got := wishes[0].Tags["GENRE"]; len(got) != c.want {
			t.Errorf("%s as %s: %v", c.is, c.name, got)
		}
	}
}
