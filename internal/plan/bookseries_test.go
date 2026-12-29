package plan_test

import (
	"maps"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// The page edits the first series; the others and their parts stay.
func TestEditBookMoreSeries(t *testing.T) {
	saga := []model.BookSeries{{Name: "Saga", Part: "1"}}
	lists := model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"1", "7"}, "GROUPING": {"Mine"}}
	for name, c := range map[string]struct {
		tags   model.Tags
		now    []model.BookSeries
		series []string
		parts  []string
		group  []string // what GROUPING says afterwards
	}{
		"part":         {lists, []model.BookSeries{{Name: "Saga", Part: "2"}}, []string{"Saga", "All Books"}, []string{"2", "7"}, []string{"Mine"}},
		"main gone":    {lists, nil, []string{"All Books"}, []string{"7"}, []string{"Mine"}},
		"no main part": {lists, []model.BookSeries{{Name: "Saga"}}, []string{"Saga", "All Books #7"}, nil, []string{"Mine"}},
		"no last part": {model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"1"}},
			[]model.BookSeries{{Name: "Saga", Part: "2"}}, []string{"Saga", "All Books"}, []string{"2"}, nil},
		"one value": {model.Tags{"SERIES": {"Saga #1; All Books #7"}},
			[]model.BookSeries{{Name: "Saga", Part: "2"}}, []string{"Saga #2; All Books #7"}, nil, nil},
		"last gone": {model.Tags{"SERIES": {"Saga"}, "SERIES-PART": {"1"}, "GROUPING": {"Mine"}}, nil, nil, nil, nil},
		"one stays": {model.Tags{"SERIES": {"Saga"}, "SERIES-PART": {"1"}, "GROUPING": {"Mine"}},
			[]model.BookSeries{{Name: "Saga", Part: "2"}}, []string{"Saga"}, []string{"2"}, []string{"Mine"}},
	} {
		track := model.Track{Place: model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/a.m4b"}, Tags: c.tags}
		got, err := plan.EditBook(plan.BookEditing{Folder: "Ann/Fog", Was: model.Book{Series: saga}, Now: model.Book{Series: c.now},
			Tracks: []plan.Wish{{Track: track, Sum: "sum"}}}, time.Time{})
		if err != nil || len(got.Steps) < 2 {
			t.Fatalf("%s: %v", name, err)
		}
		after := maps.Clone(c.tags)
		maps.Copy(after, got.Steps[1].After)
		for tag, want := range map[string][]string{"SERIES": c.series, "SERIES-PART": c.parts, "GROUPING": c.group} {
			if !slices.Equal(after[tag], want) {
				t.Errorf("%s: %s = %q, want %q", name, tag, after[tag], want)
			}
		}
	}
}
