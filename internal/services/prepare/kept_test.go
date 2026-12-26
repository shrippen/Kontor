package prepare

import (
	"cmp"
	"fmt"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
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
		want := "map[ALBUMARTIST:[A] ALBUMARTISTS:[A] ARTIST:[B] ARTISTS:[B] ARTIST_CREDIT:[X] TRACKNUMBER:[1]]"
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

// The album has the one value and no list: a list goes only with the value it
// came with. Ann is protected; the file has Ann or Joe, MusicBrainz says Ann,
// Bob or nothing, each with a list or without.
func TestProtectedList(t *testing.T) {
	const (
		file  = "[Ann Fee]" // the list of the file stays
		brain = "[Ann Mia]" // the list of MusicBrainz
		kept  = "[Ann]"
		none  = "[]"
	)
	// file: Ann with list, Joe with list, Ann without, Joe without
	files := []struct {
		one  string
		list bool
	}{{"Ann", true}, {"Joe", true}, {"Ann", false}, {"Joe", false}}
	rows := []struct {
		one  string // what MusicBrainz names, "" for nothing
		list bool
		want [4]string
	}{
		{"Ann", true, [4]string{brain, brain, brain, brain}},
		{"Ann", false, [4]string{file, kept, none, none}},
		{"Bob", true, [4]string{file, kept, kept, kept}},
		{"Bob", false, [4]string{file, kept, none, none}},
		{"", true, [4]string{file, kept, kept, kept}},
		{"", false, [4]string{file, kept, none, none}},
	}
	for single, list := range map[string]string{"ARTIST": "ARTISTS", "ALBUMARTIST": "ALBUMARTISTS"} {
		old := model.Track{Tags: model.Tags{"TRACKNUMBER": {"1"}, single: {"Ann"}}}
		keeps := protected{tags: []string{single, list}, tracks: []model.Track{old}}
		for _, row := range rows {
			for i, f := range files {
				now := model.Tags{"TRACKNUMBER": {"1"}, single: {f.one}}
				if f.list {
					now[list] = []string{f.one, "Fee"}
				}
				wish := model.Tags{"TRACKNUMBER": {"1"}}
				if row.one != "" {
					wish[single] = []string{row.one}
				}
				if row.list {
					wish[list] = []string{cmp.Or(row.one, "Bob"), "Mia"}
				}
				keeps.apply(now, wish)

				got := plan.Merge(now, wish)
				if fmt.Sprint(got[list]) != row.want[i] || fmt.Sprint(got[single]) != kept {
					t.Errorf("%s: file %v, MusicBrainz %q list %v: %v, want %s",
						single, now, row.one, row.list, got, row.want[i])
				}
			}
		}
	}
}
