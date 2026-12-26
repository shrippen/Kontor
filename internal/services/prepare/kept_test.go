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

// A protected artist is protected in the field of one value and in the list:
// both get the album's own, or neither is written.
func TestProtectedPlural(t *testing.T) {
	old := model.Track{Tags: model.Tags{"TRACKNUMBER": {"1"}, "ALBUMARTIST": {"A"}, "ALBUMARTISTS": {"A"}, "ARTIST": {"B"}, "ARTIST_CREDIT": {"C"}}}
	for _, tags := range [][]string{{"ALBUMARTIST", "ARTIST"}, {"ALBUMARTISTS", "ARTISTS"}} {
		kept := protected{tags: tags, tracks: []model.Track{old}}
		wish := model.Tags{"TRACKNUMBER": {"1"}, "ALBUMARTIST": {"X"}, "ALBUMARTISTS": {"X"}, "ARTIST": {"X"}, "ARTISTS": {"X"}, "ARTIST_CREDIT": {"X"}}
		kept.apply(model.Tags{}, wish)
		want := "map[ALBUMARTIST:[A] ALBUMARTISTS:[A] ARTIST:[B] ARTIST_CREDIT:[X] TRACKNUMBER:[1]]"
		if got := fmt.Sprint(wish); got != want {
			t.Errorf("%q: %s, want %s", tags, got, want)
		}
	}
}

// An album with one of the two fields only: the file does not keep another name
// in the other one.
func TestProtectedPluralLacking(t *testing.T) {
	for has, tags := range map[string]string{"ALBUMARTIST": "ALBUMARTISTS", "ALBUMARTISTS": "ALBUMARTIST"} {
		old := model.Track{Tags: model.Tags{"TRACKNUMBER": {"1"}, has: {"A"}}}
		kept := protected{tags: []string{has}, tracks: []model.Track{old}}
		now := model.Tags{"ALBUMARTIST": {"X"}, "ALBUMARTISTS": {"X"}}
		wish := model.Tags{"TRACKNUMBER": {"1"}, has: {"Y"}, tags: {"Y"}}
		kept.apply(now, wish)
		want := "map[ALBUMARTIST:[A] ALBUMARTISTS:[A] TRACKNUMBER:[1]]"
		if got := fmt.Sprint(wish); got != want {
			t.Errorf("only %s: %s, want %s", has, got, want)
		}
	}
}

// The album has no list: that of the file stays where its one value is the
// protected one anyway, else the protected value takes its place.
func TestProtectedList(t *testing.T) {
	for single, list := range map[string]string{"ARTIST": "ARTISTS", "ALBUMARTIST": "ALBUMARTISTS"} {
		for kept, c := range map[string]struct {
			now  model.Tags
			want string // the list the file is to get, "" to keep its own
		}{
			"A feat. B": {now: model.Tags{single: {"A feat. B"}, list: {"A", "B"}}},
			"久石譲":       {now: model.Tags{single: {"Joe Hisaishi"}, list: {"Joe Hisaishi"}}, want: "[久石譲]"},
		} {
			old := model.Track{Tags: model.Tags{"TRACKNUMBER": {"1"}, single: {kept}}}
			keeps := protected{tags: []string{single, list}, tracks: []model.Track{old}}
			wish := model.Tags{"TRACKNUMBER": {"1"}, list: {"X"}}
			keeps.apply(c.now, wish)

			got := ""
			if values := wish[list]; values != nil {
				got = fmt.Sprint(values)
			}
			if got != c.want || fmt.Sprint(wish[single]) != "["+kept+"]" {
				t.Errorf("%s %q: %v", single, kept, wish)
			}
		}
	}
}
