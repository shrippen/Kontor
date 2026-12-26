package checks

import (
	"fmt"
	"testing"

	"kontor/internal/model"
)

// What all share is one row, titles one per file; an absent wish is not
// compared, an empty one removes; the other script of a name is right.
func TestCompare(t *testing.T) {
	row := func(name string, tags model.Tags) model.TrackRow {
		return model.TrackRow{Name: name, Track: model.Track{Tags: tags}}
	}
	tracks := []model.TrackRow{
		row("1", model.Tags{"ALBUM": {"Fog"}, "TITLE": {"One"}, "ARTIST": {"久石譲"}, "COMMENT": {"x"}}),
		row("2", model.Tags{"ALBUM": {"Fog"}, "TITLE": {"Two"}, "ARTIST": {"久石譲"}}),
	}
	wanted := []model.Tags{
		{"ALBUM": {"Fog"}, "TITLE": {"One!"}, "ARTIST": {"Joe"}, "COMMENT": nil, "GENRE": {"Pop"}},
		{"ALBUM": {"Fog"}, "TITLE": {"Two"}, "ARTIST": {"Joe"}, "COMMENT": nil},
	}
	also := []model.Tags{{"ARTIST": {"久石譲"}}, {"ARTIST": {"久石譲"}}}

	got := ""
	for _, field := range Compare(tracks, wanted, also) {
		got += fmt.Sprintf("%s %v %v %v;", field.Tag, field.Album, field.Differ, field.Rows)
	}
	want := "ALBUM true false [{ [Fog] [Fog]}];ARTIST true false [{ [久石譲] [Joe]}];COMMENT false true [{1 [x] []}];" +
		"GENRE false true [{1 [] [Pop]}];TITLE false true [{1 [One] [One!]}];"
	if got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
}
