package checks

import (
	"fmt"
	"testing"

	"kontor/internal/model"
)

// What all share is one row, titles one per file; an absent wish is not
// compared, an empty one removes.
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

	got := ""
	for _, field := range Compare(tracks, wanted) {
		got += fmt.Sprintf("%s %v %v %v;", field.Tag, field.Album, field.Differ, field.Rows)
	}
	want := "ALBUM true false [{ [Fog] [Fog] false}];ARTIST true true [{ [久石譲] [Joe] false}];COMMENT false true [{1 [x] [] false}];" +
		"GENRE false true [{1 [] [Pop] false}];TITLE false true [{1 [One] [One!] false}];"
	if got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
}
