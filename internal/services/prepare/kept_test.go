package prepare

import (
	"fmt"
	"testing"

	"kontor/internal/model"
)

// A value all tracks share is kept for every new one, another for the track
// of the same number; without one the file keeps its own.
func TestProtectedApply(t *testing.T) {
	old := func(number, title, genre string) model.Track {
		return model.Track{Tags: model.Tags{"TRACKNUMBER": {number}, "TITLE": {title}, "GENRE": {genre}}}
	}
	kept := protected{tags: []string{"TITLE", "GENRE", "DATE"}, tracks: []model.Track{old("1", "A", "Folk"), old("2", "B", "Folk")}}

	for number, want := range map[string]string{
		"2": "map[GENRE:[Folk] TITLE:[B] TRACKNUMBER:[2]]",
		"3": "map[GENRE:[Folk] TRACKNUMBER:[3]]",
	} {
		wish := model.Tags{"TRACKNUMBER": {number}, "TITLE": {"new"}, "GENRE": {"Pop"}, "YEAR": {"2001"}}
		kept.apply(model.Tags{}, wish)
		if got := fmt.Sprint(wish); got != want {
			t.Errorf("track %s: %s, want %s", number, got, want)
		}
	}
}
