package plan_test

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// written are the tags of a file after what is planned for it.
func written(t *testing.T, has model.Tags, was, now model.Book) (model.Tags, error) {
	t.Helper()
	track := model.Track{Place: model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/a.m4b"}, Tags: has}
	got, err := plan.EditBook(plan.BookEditing{Folder: "Ann/Fog", Was: was, Now: now, Tracks: []plan.Wish{{Track: track, Sum: "sum"}}}, time.Time{})
	if err != nil {
		return nil, err
	}
	after := maps.Clone(has)
	for _, step := range got.Steps {
		if step.Kind == model.StepCopy {
			maps.Copy(after, step.After)
		}
	}
	return after, nil
}

func series(name, part string) []model.BookSeries {
	return []model.BookSeries{{Name: name, Part: part}}
}

// The page edits the first series; the others and their parts stay, and what
// is written reads as wished.
func TestEditBookMoreSeries(t *testing.T) {
	lists := model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"1", "7"}, "GROUPING": {"Mine"}}
	one := func(more model.Tags) model.Tags {
		out := model.Tags{"SERIES": {"Saga"}, "SERIES-PART": {"1"}}
		maps.Copy(out, more)
		return out
	}
	for name, c := range map[string]struct {
		has  model.Tags
		now  []model.BookSeries
		want model.Tags // of these tags; nil for gone
	}{
		"part":         {lists, series("Saga", "2"), model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"2", "7"}, "GROUPING": {"Mine"}}},
		"main gone":    {lists, nil, model.Tags{"SERIES": {"All Books"}, "SERIES-PART": {"7"}, "GROUPING": {"Mine"}}},
		"no main part": {lists, series("Saga", ""), model.Tags{"SERIES": {"Saga", "All Books #7"}, "SERIES-PART": nil, "GROUPING": {"Mine"}}},
		"no last part": {model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"1"}}, series("Saga", "2"),
			model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"2"}}},
		"one value": {model.Tags{"SERIES": {"Saga #1; All Books #7"}}, series("Saga", "2"),
			model.Tags{"SERIES": {"Saga #2; All Books #7"}, "SERIES-PART": nil}},
		"last gone": {one(model.Tags{"GROUPING": {"Mine"}, "MVNM": {"Other"}, "MVIN": {"3"}}), nil,
			model.Tags{"SERIES": nil, "SERIES-PART": nil, "GROUPING": nil, "MVNM": nil, "MVIN": nil}},

		"other movement": {one(model.Tags{"MVNM": {"All Books"}, "MVIN": {"7"}}), series("Saga", "2"),
			model.Tags{"SERIES-PART": {"2"}, "MVNM": {"All Books"}, "MVIN": {"7"}}},
		"other show": {one(model.Tags{"TVSHOW": {"All Books"}, "TVEPISODEID": {"7"}}), series("Saga", ""),
			model.Tags{"SERIES-PART": nil, "TVSHOW": {"All Books"}, "TVEPISODEID": {"7"}}},
		"same movement": {one(model.Tags{"MVNM": {"Saga"}, "MVIN": {"1"}, "TVSHOW": {"Saga #1"}}), series("Saga", "2"),
			model.Tags{"MVNM": nil, "MVIN": nil, "TVSHOW": nil}},
		"show is source": {model.Tags{"TVSHOW": {"Saga"}, "TVEPISODEID": {"1"}}, series("Saga", "2"),
			model.Tags{"SERIES": {"Saga"}, "SERIES-PART": {"2"}, "TVSHOW": nil, "TVEPISODEID": nil}},
		"other PART":   {one(model.Tags{"PART": {"9"}}), series("Saga", "2"), model.Tags{"PART": {"9"}}},
		"same PART":    {one(model.Tags{"PART": {"1"}}), series("Saga", "2"), model.Tags{"PART": nil}},
		"PART in way":  {one(model.Tags{"PART": {"9"}}), series("Saga", ""), model.Tags{"PART": nil}},
		"episode only": {one(model.Tags{"TVEPISODEID": {"9"}}), series("Saga", "2"), model.Tags{"TVEPISODEID": {"9"}}},

		"no number": {model.Tags{"SERIES": {"Saga #1; All Books #7"}}, series("Saga", "Prequel"),
			model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"Prequel", "7"}}},
		"parts joined": {model.Tags{"SERIES": {"Saga; All Books"}, "SERIES-PART": {"1; 7"}}, series("Saga", "2"),
			model.Tags{"SERIES": {"Saga #2; All Books #7"}, "SERIES-PART": nil}},
		"twice": {lists, series("All Books", "7"), model.Tags{"SERIES": {"All Books"}, "SERIES-PART": {"7"}}},
	} {
		was := plan.ReadBook(c.has)
		now := was
		now.Series = c.now
		after, err := written(t, c.has, was, now)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for tag, want := range c.want {
			if !slices.Equal(after[tag], want) {
				t.Errorf("%s: %s = %q, want %q", name, tag, after[tag], want)
			}
		}
		// Without a series another tag may name one.
		if got := plan.ReadBook(after).Series; c.now != nil && !slices.Equal(got, c.now) {
			t.Errorf("%s: read %v, want %v", name, got, c.now)
		}
	}
}

// What cannot be written so that it reads again is refused.
func TestEditBookPartRefused(t *testing.T) {
	for name, c := range map[string]struct {
		has model.Tags
		now []model.BookSeries
	}{
		"gap before a word": {model.Tags{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"1", "Prequel"}}, series("Saga", "")},
		"semicolon":         {model.Tags{"SERIES": {"Saga"}, "SERIES-PART": {"1"}}, series("Saga", "1;2")},
	} {
		was := plan.ReadBook(c.has)
		now := was
		now.Series = c.now
		if after, err := written(t, c.has, was, now); !errors.Is(err, plan.ErrPart) {
			t.Errorf("%s: %v %v", name, after, err)
		}
	}
}

// A text that is not the description stays.
func TestEditBookOtherTexts(t *testing.T) {
	has := model.Tags{"PODCASTDESC": {"Old."}, "DESCRIPTION": {"Another."}, "COMMENT": {"Ripped by me."}}
	was := plan.ReadBook(has)
	now := was
	now.Description = "New."
	after, err := written(t, has, was, now)
	if err != nil {
		t.Fatal(err)
	}
	for tag, want := range map[string]string{"PODCASTDESC": "New.", "DESCRIPTION": "Another.", "COMMENT": "Ripped by me."} {
		if !slices.Equal(after[tag], []string{want}) {
			t.Errorf("%s = %q, want %q", tag, after[tag], want)
		}
	}
}
